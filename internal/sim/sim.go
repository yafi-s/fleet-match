// Package sim replays seeded synthetic demand through a dispatch policy over
// time: drivers become busy and reappear at the drop-off, and riders who are not
// assigned in time cancel. Everything is integer milliseconds and deterministic.
package sim

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"sort"

	"github.com/yafi-s/fleet-match/dispatch"
	"github.com/yafi-s/fleet-match/internal/city"
)

const minute = int64(60_000)

// Config describes the demand and the clock. Riders arriving during the warm-up
// and cool-down load the fleet but are not measured.
type Config struct {
	Side               int
	ArrivalsPerMinute  float64
	Downtown           float64 // probability that a pickup is drawn from the hotspot
	MinPatience        int64   // an unassigned rider cancels after MinPatience..MaxPatience
	MaxPatience        int64
	PickupDeadline     int64 // no pickup later than this after the request
	Warmup, Span, Cool int64
}

func DefaultConfig() Config {
	return Config{
		Side: 40, ArrivalsPerMinute: 20, Downtown: 0.7,
		MinPatience: 1 * minute, MaxPatience: 5 * minute, PickupDeadline: 10 * minute,
		Warmup: 30 * minute, Span: 120 * minute, Cool: 15 * minute,
	}
}

// Rider is a request plus the moment they give up if still unassigned.
type Rider struct {
	dispatch.Request
	CancelAt int64
}

// World is one seed's city, demand and driver start nodes. Every policy and
// fleet size replays the same World, so comparisons are paired.
type World struct {
	Config   Config
	Graph    *dispatch.Graph
	Riders   []Rider // by RequestedAt
	starts   []int
	MeanTrip float64 // milliseconds, over this World's riders
}

const maxFleet = 1000

func NewWorld(ctx context.Context, cfg Config, seed int64) (*World, error) {
	if cfg.Side < 2 || cfg.ArrivalsPerMinute <= 0 || cfg.MinPatience < 0 || cfg.MaxPatience < cfg.MinPatience || cfg.PickupDeadline < 0 || cfg.Span <= 0 {
		return nil, errors.New("invalid simulation config")
	}
	rng := rand.New(rand.NewSource(seed))
	c := city.New(rng, cfg.Side)
	g, err := dispatch.NewGraph(c.Nodes(), uint64(seed), c.Edges)
	if err != nil {
		return nil, err
	}
	w := &World{Config: cfg, Graph: g}
	for i := 0; i < maxFleet; i++ {
		w.starts = append(w.starts, c.Uniform(rng))
	}
	clock := 0.0
	for i := 0; ; i++ {
		clock += rng.ExpFloat64() / cfg.ArrivalsPerMinute * float64(minute)
		at := int64(clock)
		if at >= cfg.Warmup+cfg.Span+cfg.Cool {
			break
		}
		r := dispatch.Request{ID: city.ID('r', i), Pickup: c.Demand(rng, cfg.Downtown), Dropoff: c.Uniform(rng), RequestedAt: at, LatestPickup: at + cfg.PickupDeadline}
		w.Riders = append(w.Riders, Rider{r, at + cfg.MinPatience + rng.Int63n(cfg.MaxPatience-cfg.MinPatience+1)})
	}
	if len(w.Riders) == 0 {
		return nil, errors.New("no riders arrived")
	}
	for _, r := range w.Riders {
		dist, err := g.Distances(ctx, r.Pickup)
		if err != nil {
			return nil, err
		}
		w.MeanTrip += float64(dist[r.Dropoff]) / float64(len(w.Riders))
	}
	return w, nil
}

// Fleet converts a supply ratio to a driver count. At ratio 1 the fleet could
// just carry all demand if driving to pickups took no time.
func (w *World) Fleet(ratio float64) int {
	return int(math.Round(ratio * w.Config.ArrivalsPerMinute / float64(minute) * w.MeanTrip))
}

type Matcher func(context.Context, *dispatch.Graph, int64, []dispatch.Driver, []dispatch.Request) (dispatch.Result, error)

// Policy runs Match every Window milliseconds or, when Window is zero, at every
// arrival and at every drop-off while riders are waiting.
type Policy struct {
	Name   string
	Window int64
	Match  Matcher
}

// Outcome covers riders requested, and driver time spent, inside the measured span.
type Outcome struct {
	Drivers         int     `json:"drivers"`
	Requests        int     `json:"requests"`
	Served          int     `json:"served"`
	ServedRate      float64 `json:"served_rate"`
	WaitP50         float64 `json:"wait_p50_s"`
	WaitP95         float64 `json:"wait_p95_s"`
	MeanAssignDelay float64 `json:"mean_assign_delay_s"`
	MeanDrive       float64 `json:"mean_drive_to_pickup_s"`
	OnTrip          float64 `json:"driver_on_trip"`
	ToPickup        float64 `json:"driver_to_pickup"`
}

// Trip is one committed assignment.
type Trip struct {
	Driver, Rider                  int
	AssignedAt, PickupAt, FinishAt int64
}

func Run(ctx context.Context, w *World, fleet int, p Policy) (Outcome, []Trip, error) {
	if fleet < 1 || fleet > len(w.starts) || p.Window < 0 {
		return Outcome{}, nil, fmt.Errorf("fleet of %d or window of %d ms is out of range", fleet, p.Window)
	}
	type state struct {
		node   int
		freeAt int64
	}
	drivers := make([]state, fleet)
	for i := range drivers {
		drivers[i].node = w.starts[i]
	}
	var trips []Trip
	var waiting []int
	arrived := 0
	end := w.Config.Warmup + w.Config.Span + w.Config.Cool
	for now := p.Window; ; {
		for arrived < len(w.Riders) && w.Riders[arrived].RequestedAt <= now {
			waiting = append(waiting, arrived)
			arrived++
		}
		waiting = slices.DeleteFunc(waiting, func(r int) bool { return w.Riders[r].CancelAt <= now })
		var idle []dispatch.Driver
		for i, d := range drivers {
			if d.freeAt <= now {
				idle = append(idle, dispatch.Driver{ID: city.ID('d', i), Node: d.node})
			}
		}
		if len(idle) > 0 && len(waiting) > 0 {
			batch := make([]dispatch.Request, len(waiting))
			for k, r := range waiting {
				batch[k] = w.Riders[r].Request
			}
			result, err := p.Match(ctx, w.Graph, now, idle, batch)
			if err != nil {
				return Outcome{}, nil, err
			}
			taken := map[int]bool{}
			for _, m := range result.Matches {
				i, r := number(m.Driver), number(m.Request)
				if drivers[i].freeAt > now || taken[r] {
					return Outcome{}, nil, fmt.Errorf("policy %s reused %s or %s", p.Name, m.Driver, m.Request)
				}
				taken[r] = true
				drivers[i] = state{w.Riders[r].Dropoff, m.FinishAt}
				trips = append(trips, Trip{i, r, now, m.PickupAt, m.FinishAt})
			}
			waiting = slices.DeleteFunc(waiting, func(r int) bool { return taken[r] })
		}
		if p.Window > 0 {
			now += p.Window
		} else {
			next := end
			if arrived < len(w.Riders) {
				next = w.Riders[arrived].RequestedAt
			}
			if len(waiting) > 0 {
				for _, d := range drivers {
					if d.freeAt > now {
						next = min(next, d.freeAt)
					}
				}
			}
			now = next
		}
		if now >= end {
			return measure(w, fleet, trips), trips, nil
		}
	}
}

func number(id string) int {
	n := 0
	for _, c := range id[1:] {
		n = n*10 + int(c-'0')
	}
	return n
}

func measure(w *World, fleet int, trips []Trip) Outcome {
	from, to := w.Config.Warmup, w.Config.Warmup+w.Config.Span
	out := Outcome{Drivers: fleet}
	inSpan := func(at int64) bool { return at >= from && at < to }
	for _, r := range w.Riders {
		if inSpan(r.RequestedAt) {
			out.Requests++
		}
	}
	var waits []int64
	var delay, drive, onTrip, toPickup int64
	overlap := func(a, b int64) int64 { return max(0, min(b, to)-max(a, from)) }
	for _, t := range trips {
		onTrip += overlap(t.PickupAt, t.FinishAt)
		toPickup += overlap(t.AssignedAt, t.PickupAt)
		if asked := w.Riders[t.Rider].RequestedAt; inSpan(asked) {
			waits = append(waits, t.PickupAt-asked)
			delay += t.AssignedAt - asked
			drive += t.PickupAt - t.AssignedAt
		}
	}
	out.Served = len(waits)
	if out.Requests > 0 {
		out.ServedRate = float64(out.Served) / float64(out.Requests)
	}
	if n := len(waits); n > 0 {
		sort.Slice(waits, func(i, j int) bool { return waits[i] < waits[j] })
		at := func(q int) float64 { return float64(waits[(n*q+99)/100-1]) / 1000 }
		out.WaitP50, out.WaitP95 = at(50), at(95)
		out.MeanAssignDelay = float64(delay) / float64(n) / 1000
		out.MeanDrive = float64(drive) / float64(n) / 1000
	}
	capacity := float64(int64(fleet) * w.Config.Span)
	out.OnTrip, out.ToPickup = float64(onTrip)/capacity, float64(toPickup)/capacity
	return out
}
