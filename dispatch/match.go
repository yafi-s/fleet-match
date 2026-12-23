package dispatch

import (
	"cmp"
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

type Driver struct {
	ID          string
	Node        int
	AvailableAt int64
}
type Request struct {
	ID           string
	Pickup       int
	Dropoff      int
	RequestedAt  int64
	LatestPickup int64
}
type Match struct {
	Driver   string `json:"driver"`
	Request  string `json:"request"`
	PickupAt int64  `json:"pickup_at_ms"`
	FinishAt int64  `json:"finish_at_ms"`
	Wait     int64  `json:"wait_ms"`
}
type Result struct {
	GraphVersion   uint64   `json:"graph_version"`
	Matches        []Match  `json:"matches"`
	Unassigned     []string `json:"unassigned"`
	TotalWait      int64    `json:"total_wait_ms"`
	FeasiblePairs  int      `json:"feasible_pairs"`
	RoutingQueries int      `json:"routing_queries"`
}

// Objective says which assignment to prefer among those serving the most riders.
type Objective int

const (
	// MinWait minimizes total pickup time minus request time. When drivers are
	// scarce the time a rider has already waited counts against serving them, so
	// new riders displace old ones.
	MinWait Objective = iota
	// MinTravel minimizes total time from now to pickup. It ranks every
	// assignment of the same riders as MinWait does, but ignores rider age when
	// choosing whom to serve.
	MinTravel
)

type candidate struct {
	driver int32
	pickup int64
}

const unrouted int64 = -1

type prepared struct {
	drivers  []Driver
	requests []Request
	pairs    [][]candidate // by request, in driver order
	trips    []int64       // pickup to dropoff, or unrouted
	queries  int
}

func prepare(ctx context.Context, g *Graph, now int64, drivers []Driver, requests []Request) (prepared, error) {
	p := prepared{drivers: slices.Clone(drivers), requests: slices.Clone(requests)}
	if g == nil || now < 0 || now > maxTime || len(drivers) > 1000 || len(requests) > 1000 {
		return p, errors.New("invalid batch limits")
	}
	slices.SortFunc(p.drivers, func(a, b Driver) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(p.requests, func(a, b Request) int { return strings.Compare(a.ID, b.ID) })
	nodes := g.nodes()
	for i, d := range p.drivers {
		if d.ID == "" || d.Node < 0 || d.Node >= nodes || d.AvailableAt < 0 || d.AvailableAt > maxTime || (i > 0 && d.ID == p.drivers[i-1].ID) {
			return p, errors.New("invalid/duplicate driver")
		}
	}
	for i, r := range p.requests {
		if r.ID == "" || r.Pickup < 0 || r.Pickup >= nodes || r.Dropoff < 0 || r.Dropoff >= nodes || r.RequestedAt < 0 || r.RequestedAt > now || r.LatestPickup < r.RequestedAt || r.LatestPickup > maxTime || (i > 0 && r.ID == p.requests[i-1].ID) {
			return p, errors.New("invalid/duplicate request")
		}
	}
	if err := ctx.Err(); err != nil {
		return p, err
	}
	p.pairs = make([][]candidate, len(p.requests))
	p.trips = make([]int64, len(p.requests))
	if len(p.drivers) == 0 || len(p.requests) == 0 {
		return p, nil
	}
	if err := p.findPairs(ctx, g, now); err != nil {
		return p, err
	}
	// A rider who cannot reach the dropoff is infeasible. Within a component that
	// cannot happen, so only the rest need a route before matching.
	var unsure []int32
	for j, r := range p.requests {
		p.trips[j] = unrouted
		if len(p.pairs[j]) > 0 && g.component[r.Pickup] != g.component[r.Dropoff] {
			unsure = append(unsure, int32(j))
		}
	}
	if err := p.routeTrips(ctx, g, unsure); err != nil {
		return p, err
	}
	for _, j := range unsure {
		if !Reachable(p.trips[j]) {
			p.pairs[j] = nil
		}
	}
	return p, nil
}

// routeTrips fills in trip durations. The searches are independent, so they are
// shared among up to GOMAXPROCS goroutines; the result does not depend on how.
func (p *prepared) routeTrips(ctx context.Context, g *Graph, requests []int32) error {
	workers := min(runtime.GOMAXPROCS(0), len(requests))
	errs := make([]error, workers)
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			forward, backward := newSearch(g.nodes()), newSearch(g.nodes())
			for {
				k := int(next.Add(1)) - 1
				if k >= len(requests) {
					return
				}
				j := requests[k]
				p.trips[j], errs[w] = between(ctx, g, forward, backward, p.requests[j].Pickup, p.requests[j].Dropoff)
				if errs[w] != nil {
					return
				}
			}
		}()
	}
	wg.Wait()
	p.queries += len(requests)
	return errors.Join(errs...)
}

// findPairs records every driver who can reach each pickup by its deadline. It
// searches from whichever side has fewer distinct nodes, and stops each search
// at the latest useful arrival or once every node on the other side is settled.
// Neither stop can drop a feasible pair.
func (p *prepared) findPairs(ctx context.Context, g *Graph, now int64) error {
	s := newSearch(g.nodes())
	driversAt, requestsAt := map[int32][]int32{}, map[int32][]int32{}
	earliest, latest := infinity, int64(-1)
	for i, d := range p.drivers {
		driversAt[int32(d.Node)] = append(driversAt[int32(d.Node)], int32(i))
		earliest = min(earliest, max(now, d.AvailableAt))
	}
	for j, r := range p.requests {
		requestsAt[int32(r.Pickup)] = append(requestsAt[int32(r.Pickup)], int32(j))
		latest = max(latest, r.LatestPickup)
	}
	sources, targets, arcs := requestsAt, driversAt, &g.in
	fromDrivers := len(driversAt) < len(requestsAt)
	if fromDrivers {
		sources, targets, arcs = driversAt, requestsAt, &g.out
	}
	for source, here := range sources {
		budget := int64(-1)
		for _, k := range here {
			if fromDrivers {
				budget = max(budget, latest-max(now, p.drivers[k].AvailableAt))
			} else {
				budget = max(budget, p.requests[k].LatestPickup-earliest)
			}
		}
		if budget < 0 {
			continue
		}
		p.queries++
		s.start(int(source))
		for left := len(targets); left > 0 && s.frontier() <= budget; {
			if err := s.poll(ctx); err != nil {
				return err
			}
			u, ok := s.settle(arcs)
			if !ok {
				break
			}
			there := targets[u.node]
			if len(there) == 0 {
				continue
			}
			left--
			for _, a := range here {
				for _, b := range there {
					i, j := b, a
					if fromDrivers {
						i, j = a, b
					}
					pickup := max(now, p.drivers[i].AvailableAt) + u.distance
					if pickup <= p.requests[j].LatestPickup {
						p.pairs[j] = append(p.pairs[j], candidate{i, pickup})
					}
				}
			}
		}
	}
	for _, row := range p.pairs {
		slices.SortFunc(row, func(a, b candidate) int { return int(a.driver - b.driver) })
	}
	return nil
}

// Solve lexicographically maximizes matched requests, then minimizes total pickup
// wait. It does not sacrifice a feasible rider to improve the average of others.
func Solve(ctx context.Context, g *Graph, now int64, drivers []Driver, requests []Request) (Result, error) {
	return SolveFor(ctx, g, now, drivers, requests, MinWait)
}

// SolveFor is Solve with an explicit secondary objective.
func SolveFor(ctx context.Context, g *Graph, now int64, drivers []Driver, requests []Request, objective Objective) (Result, error) {
	if objective != MinWait && objective != MinTravel {
		return Result{}, errors.New("unknown objective")
	}
	p, err := prepare(ctx, g, now, drivers, requests)
	if err != nil {
		return Result{}, err
	}
	since := make([]int64, len(p.requests))
	for j, r := range p.requests {
		since[j] = now
		if objective == MinWait {
			since[j] = r.RequestedAt
		}
	}
	a, err := assign(ctx, p.pairs, since, len(p.drivers))
	if err != nil {
		return Result{}, err
	}
	return p.result(ctx, g, a.driverOf)
}

// Greedy serves requests oldest first (ties by ID), each with the free driver who
// can arrive soonest.
func Greedy(ctx context.Context, g *Graph, now int64, drivers []Driver, requests []Request) (Result, error) {
	p, err := prepare(ctx, g, now, drivers, requests)
	if err != nil {
		return Result{}, err
	}
	order := make([]int, len(p.requests))
	for j := range order {
		order[j] = j
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Compare(p.requests[a].RequestedAt, p.requests[b].RequestedAt)
	})
	used, driverOf := make([]bool, len(p.drivers)), unmatched(len(p.requests))
	for _, j := range order {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		best := infinity
		for _, c := range p.pairs[j] {
			if !used[c.driver] && c.pickup < best {
				best, driverOf[j] = c.pickup, c.driver
			}
		}
		if driverOf[j] >= 0 {
			used[driverOf[j]] = true
		}
	}
	return p.result(ctx, g, driverOf)
}

// GreedyNearest repeatedly commits the driver and rider who can meet soonest
// (ties by request, then driver ID).
func GreedyNearest(ctx context.Context, g *Graph, now int64, drivers []Driver, requests []Request) (Result, error) {
	p, err := prepare(ctx, g, now, drivers, requests)
	if err != nil {
		return Result{}, err
	}
	type pair struct {
		candidate
		request int32
	}
	var pairs []pair
	for j, row := range p.pairs {
		for _, c := range row {
			pairs = append(pairs, pair{c, int32(j)})
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	slices.SortStableFunc(pairs, func(a, b pair) int { return cmp.Compare(a.pickup, b.pickup) })
	used, driverOf := make([]bool, len(p.drivers)), unmatched(len(p.requests))
	for _, c := range pairs {
		if !used[c.driver] && driverOf[c.request] < 0 {
			used[c.driver], driverOf[c.request] = true, c.driver
		}
	}
	return p.result(ctx, g, driverOf)
}

func unmatched(n int) []int32 {
	out := make([]int32, n)
	for i := range out {
		out[i] = -1
	}
	return out
}

func (p *prepared) result(ctx context.Context, g *Graph, driverOf []int32) (Result, error) {
	var served []int32
	for j, i := range driverOf {
		if i >= 0 && p.trips[j] == unrouted {
			served = append(served, int32(j))
		}
	}
	if err := p.routeTrips(ctx, g, served); err != nil {
		return Result{}, err
	}
	out := Result{GraphVersion: g.version, Matches: []Match{}, Unassigned: []string{}, RoutingQueries: p.queries}
	for j, r := range p.requests {
		out.FeasiblePairs += len(p.pairs[j])
		i := driverOf[j]
		if i < 0 {
			out.Unassigned = append(out.Unassigned, r.ID)
			continue
		}
		for _, c := range p.pairs[j] {
			if c.driver == i {
				wait := c.pickup - r.RequestedAt
				out.Matches = append(out.Matches, Match{p.drivers[i].ID, r.ID, c.pickup, c.pickup + p.trips[j], wait})
				out.TotalWait += wait
			}
		}
	}
	return out, ctx.Err()
}
