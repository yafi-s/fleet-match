// Command scale times one batch solve against drivers, riders and graph size,
// for the original solver ("before") and the current one ("after"), and fails if
// the two ever disagree on riders served or total wait.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"runtime/pprof"
	"slices"
	"strings"
	"time"

	"github.com/yafi-s/fleet-match/dispatch"
	"github.com/yafi-s/fleet-match/internal/city"
	"github.com/yafi-s/fleet-match/internal/reference"
)

type scenario struct {
	name                    string
	side, drivers, requests int
	minWait, maxWait        int64
	after, before           int // batches timed; the original is too slow for as many
}

const minute = int64(60_000)

var scenarios = []scenario{
	// Graph size, at a fixed 200 x 200 batch.
	{"nodes-1k", 30, 200, 200, 3 * minute, 8 * minute, 200, 100},
	{"nodes-10k", 100, 200, 200, 3 * minute, 8 * minute, 200, 30},
	{"nodes-90k", 300, 200, 200, 3 * minute, 8 * minute, 100, 2},
	// Batch size, at a fixed 10,000-node graph.
	{"batch-50", 100, 50, 50, 3 * minute, 8 * minute, 200, 100},
	{"batch-1000", 100, 1000, 1000, 3 * minute, 8 * minute, 100, 5},
	// Lopsided supply.
	{"scarce", 100, 50, 1000, 3 * minute, 8 * minute, 200, 12},
	{"idle", 100, 1000, 50, 3 * minute, 8 * minute, 200, 12},
	// Every driver can serve every rider, so deadlines prune nothing.
	{"loose", 30, 300, 300, 600 * minute, 600 * minute, 200, 50},
}

func main() {
	names := flag.String("scenarios", "", "comma-separated scenario names; empty runs all")
	quick := flag.Bool("quick", false, "two batches per scenario, skipping the slowest, for CI")
	profile := flag.String("cpuprofile", "", "write a CPU profile here")
	flag.Parse()
	if err := run(*names, *quick, *profile); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(names string, quick bool, profile string) error {
	if profile != "" {
		f, err := os.Create(profile)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := pprof.StartCPUProfile(f); err != nil {
			return err
		}
		defer pprof.StopCPUProfile()
	}
	chosen := scenarios
	if names != "" {
		chosen = nil
		for _, name := range strings.Split(names, ",") {
			i := slices.IndexFunc(scenarios, func(s scenario) bool { return s.name == name })
			if i < 0 {
				return fmt.Errorf("unknown scenario %q", name)
			}
			chosen = append(chosen, scenarios[i])
		}
	}
	for _, s := range chosen {
		if quick {
			if s.name == "nodes-90k" || s.name == "batch-1000" {
				continue
			}
			s.after, s.before = 2, 2
		}
		if err := measure(s); err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
	}
	return nil
}

func measure(s scenario) error {
	ctx := context.Background()
	c := city.New(rand.New(rand.NewSource(1)), s.side)
	g, err := dispatch.NewGraph(c.Nodes(), 1, c.Edges)
	if err != nil {
		return err
	}
	old, err := reference.NewGraph(c.Nodes(), 1, c.Edges)
	if err != nil {
		return err
	}
	batch := func(b int) ([]dispatch.Driver, []dispatch.Request) {
		return c.Batch(rand.New(rand.NewSource(int64(1000+b))), s.drivers, s.requests, s.minWait, s.maxWait)
	}
	// Separate loops, so neither solver pays for the other's garbage.
	after, afterMS, err := timed(s.after, batch, func(d []dispatch.Driver, r []dispatch.Request) (dispatch.Result, error) {
		return dispatch.Solve(ctx, g, 0, d, r)
	})
	if err != nil {
		return err
	}
	before, beforeMS, err := timed(s.before, batch, func(d []dispatch.Driver, r []dispatch.Request) (dispatch.Result, error) {
		return reference.Solve(ctx, old, 0, d, r)
	})
	if err != nil {
		return err
	}
	var pairs, matched int
	for b, got := range after {
		pairs += got.FeasiblePairs
		matched += len(got.Matches)
		if b < len(before) {
			want := before[b]
			if len(got.Matches) != len(want.Matches) || got.TotalWait != want.TotalWait || got.FeasiblePairs != want.FeasiblePairs {
				return fmt.Errorf("batch %d: got %d served, wait %d, %d pairs; original %d, %d, %d", b,
					len(got.Matches), got.TotalWait, got.FeasiblePairs, len(want.Matches), want.TotalWait, want.FeasiblePairs)
			}
		}
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"scenario": s.name, "nodes": c.Nodes(), "edges": len(c.Edges), "drivers": s.drivers, "requests": s.requests,
		"mean_feasible_pairs": pairs / len(after), "mean_matched": matched / len(after), "objectives_compared": len(before),
		"after": summarize(afterMS), "before": summarize(beforeMS), "go": runtime.Version(), "gomaxprocs": runtime.GOMAXPROCS(0),
	})
}

func timed(n int, batch func(int) ([]dispatch.Driver, []dispatch.Request), solve func([]dispatch.Driver, []dispatch.Request) (dispatch.Result, error)) ([]dispatch.Result, []float64, error) {
	runtime.GC()
	results, took := make([]dispatch.Result, n), make([]float64, n)
	for b := range results {
		d, r := batch(b)
		start := time.Now()
		var err error
		if results[b], err = solve(d, r); err != nil {
			return nil, nil, err
		}
		took[b] = ms(start)
	}
	return results, took, nil
}

func ms(start time.Time) float64 { return float64(time.Since(start).Microseconds()) / 1000 }

func summarize(v []float64) map[string]any {
	slices.Sort(v)
	at := func(q int) float64 { return v[(len(v)*q+99)/100-1] } // nearest rank
	return map[string]any{"n": len(v), "p50_ms": at(50), "p99_ms": at(99), "max_ms": v[len(v)-1]}
}
