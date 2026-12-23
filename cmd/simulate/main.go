// Command simulate compares dispatch policies on the rolling-horizon simulator.
// It writes one JSON row per run to stdout and a paired summary to stderr. Both
// are functions of the flags alone, so reruns are byte-identical.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"sync"

	"github.com/yafi-s/fleet-match/dispatch"
	"github.com/yafi-s/fleet-match/internal/sim"
)

func batch(o dispatch.Objective) sim.Matcher {
	return func(ctx context.Context, g *dispatch.Graph, now int64, d []dispatch.Driver, r []dispatch.Request) (dispatch.Result, error) {
		return dispatch.SolveFor(ctx, g, now, d, r, o)
	}
}

// policies starts with the baseline that the summary compares against.
func policies(windows []int64) []sim.Policy {
	out := []sim.Policy{
		{Name: "instant-nearest", Match: dispatch.GreedyNearest},
		{Name: "instant-oldest", Match: dispatch.Greedy},
	}
	for _, w := range windows {
		out = append(out,
			sim.Policy{Name: "greedy", Window: w * 1000, Match: dispatch.GreedyNearest},
			sim.Policy{Name: "batch-wait", Window: w * 1000, Match: batch(dispatch.MinWait)},
			sim.Policy{Name: "batch-travel", Window: w * 1000, Match: batch(dispatch.MinTravel)})
	}
	return out
}

type row struct {
	Seed    int64   `json:"seed"`
	Supply  float64 `json:"supply_ratio"`
	Policy  string  `json:"policy"`
	WindowS int64   `json:"window_s"`
	sim.Outcome
}

func main() {
	seeds := flag.Int("seeds", 10, "number of seeds, starting at 1")
	quick := flag.Bool("quick", false, "small grid of settings, for CI")
	flag.Parse()
	supplies, windows := []float64{0.8, 1.0, 1.25, 1.5, 2.0}, []int64{5, 15, 30, 60}
	if *quick {
		supplies, windows = []float64{1.0, 1.5}, []int64{5, 30}
	}
	if err := run(os.Stdout, os.Stderr, *seeds, supplies, policies(windows)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(rowsTo, summaryTo io.Writer, seeds int, supplies []float64, ps []sim.Policy) error {
	if seeds < 2 {
		return fmt.Errorf("need at least 2 seeds for a spread")
	}
	ctx := context.Background()
	rows := make([][]row, seeds)
	errs := make([]error, seeds)
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for s := range rows {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			rows[s], errs[s] = runSeed(ctx, int64(s+1), supplies, ps)
		}()
	}
	wg.Wait()
	encoder := json.NewEncoder(rowsTo)
	for s := range rows {
		if errs[s] != nil {
			return errs[s]
		}
		for _, r := range rows[s] {
			if err := encoder.Encode(r); err != nil {
				return err
			}
		}
	}
	summarize(summaryTo, rows, len(ps))
	return nil
}

func runSeed(ctx context.Context, seed int64, supplies []float64, ps []sim.Policy) ([]row, error) {
	w, err := sim.NewWorld(ctx, sim.DefaultConfig(), seed)
	if err != nil {
		return nil, err
	}
	var out []row
	for _, supply := range supplies {
		for _, p := range ps {
			o, _, err := sim.Run(ctx, w, w.Fleet(supply), p)
			if err != nil {
				return nil, err
			}
			out = append(out, row{seed, supply, p.Name, p.Window / 1000, o})
		}
	}
	return out, nil
}

// summarize prints means over seeds, and the served-rate difference from the
// baseline on the same seed with its smallest and largest value.
func summarize(to io.Writer, rows [][]row, policies int) {
	fmt.Fprintln(to, "| Supply | Policy | Window | Served | vs instant-nearest, pts (min..max) | Wait p50 | Wait p95 | Drive to pickup | On trip | To pickup |")
	fmt.Fprintln(to, "| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
	n := float64(len(rows))
	for k, r := range rows[0] {
		var m sim.Outcome
		var diff float64
		low, high := math.Inf(1), math.Inf(-1)
		for s := range rows {
			o := rows[s][k].Outcome
			d := 100 * (o.ServedRate - rows[s][k-k%policies].ServedRate)
			diff, low, high = diff+d/n, min(low, d), max(high, d)
			m.ServedRate += o.ServedRate / n
			m.WaitP50 += o.WaitP50 / n
			m.WaitP95 += o.WaitP95 / n
			m.MeanDrive += o.MeanDrive / n
			m.OnTrip += o.OnTrip / n
			m.ToPickup += o.ToPickup / n
		}
		window := "event"
		if r.WindowS > 0 {
			window = fmt.Sprintf("%d s", r.WindowS)
		}
		fmt.Fprintf(to, "| %.2f | %s | %s | %.1f%% | %+.1f (%+.1f..%+.1f) | %.0f s | %.0f s | %.0f s | %.1f%% | %.1f%% |\n", r.Supply, r.Policy, window,
			100*m.ServedRate, diff, low, high, m.WaitP50, m.WaitP95, m.MeanDrive, 100*m.OnTrip, 100*m.ToPickup)
	}
}
