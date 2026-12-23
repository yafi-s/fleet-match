package dispatch_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"sync/atomic"
	"testing"

	"github.com/yafi-s/fleet-match/dispatch"
	"github.com/yafi-s/fleet-match/internal/city"
	"github.com/yafi-s/fleet-match/internal/reference"
)

// checkInstance builds a random batch and compares the solver with the original
// implementation. Small weights make ties, zero-cost cycles and unreachable
// nodes common.
func checkInstance(t *testing.T, seed int64) {
	t.Helper()
	ctx := context.Background()
	rng := rand.New(rand.NewSource(seed))
	nodes := 1 + rng.Intn(25)
	weight := int64(1 + rng.Intn(12))
	edges := make([]dispatch.Edge, rng.Intn(4*nodes))
	for i := range edges {
		edges[i] = dispatch.Edge{ID: i, From: rng.Intn(nodes), To: rng.Intn(nodes), Millis: rng.Int63n(weight), Closed: rng.Intn(8) == 0}
	}
	now := rng.Int63n(20)
	drivers := make([]dispatch.Driver, rng.Intn(20))
	for i := range drivers {
		drivers[i] = dispatch.Driver{ID: city.ID('d', i), Node: rng.Intn(nodes), AvailableAt: rng.Int63n(30)}
	}
	requests := make([]dispatch.Request, rng.Intn(20))
	for i := range requests {
		asked := rng.Int63n(now + 1)
		requests[i] = dispatch.Request{ID: city.ID('r', i), Pickup: rng.Intn(nodes), Dropoff: rng.Intn(nodes), RequestedAt: asked, LatestPickup: asked + rng.Int63n(50)}
	}
	g, err := dispatch.NewGraph(nodes, 3, edges)
	if err != nil {
		t.Fatal(err)
	}
	old, err := reference.NewGraph(nodes, 3, edges)
	if err != nil {
		t.Fatal(err)
	}
	got, err := dispatch.Solve(ctx, g, now, drivers, requests)
	if err != nil {
		t.Fatal(err)
	}
	want, err := reference.Solve(ctx, old, now, drivers, requests)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Matches) != len(want.Matches) || got.TotalWait != want.TotalWait || got.FeasiblePairs != want.FeasiblePairs {
		t.Fatalf("seed %d: got %+v\nwant %+v", seed, got, want)
	}
	checkMatches(t, old, now, drivers, requests, got)

	travel, err := dispatch.SolveFor(ctx, g, now, drivers, requests, dispatch.MinTravel)
	if err != nil {
		t.Fatal(err)
	}
	checkMatches(t, old, now, drivers, requests, travel)
	// MinTravel is MinWait for riders who all asked just now.
	fresh := append([]dispatch.Request(nil), requests...)
	for i := range fresh {
		if fresh[i].LatestPickup < now { // already expired; must stay a valid request
			fresh[i].LatestPickup, fresh[i].RequestedAt = 0, 0
			continue
		}
		fresh[i].RequestedAt = now
	}
	want, err = reference.Solve(ctx, old, now, drivers, fresh)
	if err != nil {
		t.Fatal(err)
	}
	if len(travel.Matches) != len(want.Matches) || pickupSum(travel) != pickupSum(want) {
		t.Fatalf("seed %d: MinTravel got %+v\nwant %+v", seed, travel, want)
	}
	for _, greedy := range []func(context.Context, *dispatch.Graph, int64, []dispatch.Driver, []dispatch.Request) (dispatch.Result, error){dispatch.Greedy, dispatch.GreedyNearest} {
		r, err := greedy(ctx, g, now, drivers, requests)
		if err != nil {
			t.Fatal(err)
		}
		checkMatches(t, old, now, drivers, requests, r)
		if len(r.Matches) > len(got.Matches) || 2*len(r.Matches) < len(got.Matches) {
			t.Fatalf("seed %d: greedy served %d of an optimal %d", seed, len(r.Matches), len(got.Matches))
		}
	}

	rng.Shuffle(len(drivers), func(i, j int) { drivers[i], drivers[j] = drivers[j], drivers[i] })
	rng.Shuffle(len(requests), func(i, j int) { requests[i], requests[j] = requests[j], requests[i] })
	again, err := dispatch.Solve(ctx, g, now, drivers, requests)
	if err != nil {
		t.Fatal(err)
	}
	x, _ := json.Marshal(got)
	y, _ := json.Marshal(again)
	if string(x) != string(y) {
		t.Fatalf("seed %d: result depends on input order", seed)
	}
}

func pickupSum(r dispatch.Result) (sum int64) {
	for _, m := range r.Matches {
		sum += m.PickupAt
	}
	return sum
}

// checkMatches recomputes every reported time with the original router.
func checkMatches(t *testing.T, g *reference.Graph, now int64, drivers []dispatch.Driver, requests []dispatch.Request, r dispatch.Result) {
	t.Helper()
	d, q := map[string]dispatch.Driver{}, map[string]dispatch.Request{}
	for _, x := range drivers {
		d[x.ID] = x
	}
	for _, x := range requests {
		q[x.ID] = x
	}
	var total int64
	for _, m := range r.Matches {
		driver, okD := d[m.Driver]
		rider, okR := q[m.Request]
		if !okD || !okR {
			t.Fatalf("driver or rider missing or used twice: %+v", m)
		}
		delete(d, m.Driver)
		delete(q, m.Request)
		toPickup, _ := g.Distances(context.Background(), driver.Node)
		trip, _ := g.Distances(context.Background(), rider.Pickup)
		pickup := max(now, driver.AvailableAt) + toPickup[rider.Pickup]
		if m.PickupAt != pickup || pickup > rider.LatestPickup || m.FinishAt != pickup+trip[rider.Dropoff] || !dispatch.Reachable(trip[rider.Dropoff]) || m.Wait != pickup-rider.RequestedAt {
			t.Fatalf("wrong match %+v for %+v, %+v", m, driver, rider)
		}
		total += m.Wait
	}
	if total != r.TotalWait || len(r.Unassigned) != len(q) {
		t.Fatalf("totals do not add up: %+v", r)
	}
	for _, id := range r.Unassigned {
		if _, ok := q[id]; !ok {
			t.Fatalf("%s is both served and unassigned", id)
		}
	}
}

func TestSolverMatchesOriginal(t *testing.T) {
	for seed := int64(0); seed < 2000; seed++ {
		checkInstance(t, seed)
	}
}

func FuzzSolverMatchesOriginal(f *testing.F) {
	f.Add(int64(1))
	f.Fuzz(checkInstance)
}

func TestSolverMatchesOriginalOnCity(t *testing.T) {
	c := city.New(rand.New(rand.NewSource(1)), 25)
	g, _ := dispatch.NewGraph(c.Nodes(), 1, c.Edges)
	old, _ := reference.NewGraph(c.Nodes(), 1, c.Edges)
	for _, size := range [][2]int{{60, 60}, {20, 120}, {120, 20}} {
		d, r := c.Batch(rand.New(rand.NewSource(int64(size[0]))), size[0], size[1], 60_000, 400_000)
		got, err := dispatch.Solve(context.Background(), g, 0, d, r)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := reference.Solve(context.Background(), old, 0, d, r)
		if len(got.Matches) != len(want.Matches) || got.TotalWait != want.TotalWait || got.FeasiblePairs != want.FeasiblePairs {
			t.Fatalf("%v: got %d/%d want %d/%d", size, len(got.Matches), got.TotalWait, len(want.Matches), want.TotalWait)
		}
		checkMatches(t, old, 0, d, r, got)
	}
}

// With one driver and two equidistant riders, MinWait serves whoever asked last,
// because the older rider's accrued wait counts as cost.
func TestObjectiveDecidesWhetherAgeCountsAgainstARider(t *testing.T) {
	g, _ := dispatch.NewGraph(3, 1, []dispatch.Edge{{ID: 0, From: 0, To: 1, Millis: 10}, {ID: 1, From: 0, To: 2, Millis: 11}})
	d := []dispatch.Driver{{ID: "d"}}
	r := []dispatch.Request{
		{ID: "old", Pickup: 1, Dropoff: 1, RequestedAt: 0, LatestPickup: 1000},
		{ID: "new", Pickup: 2, Dropoff: 2, RequestedAt: 100, LatestPickup: 1000},
	}
	for objective, want := range map[dispatch.Objective]string{dispatch.MinWait: "new", dispatch.MinTravel: "old"} {
		got, err := dispatch.SolveFor(context.Background(), g, 100, d, r, objective)
		if err != nil || len(got.Matches) != 1 || got.Matches[0].Request != want {
			t.Fatalf("objective %d: %+v, %v", objective, got, err)
		}
	}
	if _, err := dispatch.SolveFor(context.Background(), g, 100, d, r, dispatch.Objective(9)); err == nil {
		t.Fatal("unknown objective accepted")
	}
}

func TestGreedyServesOldestFirst(t *testing.T) {
	g, _ := dispatch.NewGraph(1, 1, nil)
	r := []dispatch.Request{{ID: "a", RequestedAt: 5, LatestPickup: 10}, {ID: "b", RequestedAt: 1, LatestPickup: 10}}
	got, err := dispatch.Greedy(context.Background(), g, 5, []dispatch.Driver{{ID: "d"}}, r)
	if err != nil || got.Matches[0].Request != "b" {
		t.Fatal(got, err)
	}
}

// countdown cancels itself after a number of Err calls, which reaches
// cancellation points that a timer would hit only by luck.
type countdown struct {
	context.Context
	left, calls atomic.Int64
}

func (c *countdown) Err() error {
	c.calls.Add(1)
	if c.left.Add(-1) < 0 {
		return context.Canceled
	}
	return nil
}

func TestCancellationAtEveryCheckpoint(t *testing.T) {
	c := city.New(rand.New(rand.NewSource(2)), 12)
	g, _ := dispatch.NewGraph(c.Nodes(), 1, c.Edges)
	d, r := c.Batch(rand.New(rand.NewSource(3)), 20, 30, 60_000, 300_000)
	for name, solve := range map[string]func(context.Context, *dispatch.Graph, int64, []dispatch.Driver, []dispatch.Request) (dispatch.Result, error){
		"solve": dispatch.Solve, "greedy": dispatch.Greedy, "nearest": dispatch.GreedyNearest,
	} {
		for left := int64(0); ; left++ {
			ctx := &countdown{Context: context.Background()}
			ctx.left.Store(left)
			got, err := solve(ctx, g, 0, d, r)
			if ctx.calls.Load() <= left { // never fired
				if err != nil || left < 5 {
					t.Fatalf("%s: %v after %d checks", name, err, left)
				}
				break
			}
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("%s ignored cancellation at check %d: %v", name, left, err)
			}
			_ = got
		}
	}
}

// The original greedy loop scanned every pair for every rider and never looked
// at the context, so a deadline could not stop its 10^9-step worst case.
func TestGreedyPollsWhileMatching(t *testing.T) {
	g, _ := dispatch.NewGraph(1, 1, nil)
	d := []dispatch.Driver{{ID: "d"}}
	r := make([]dispatch.Request, 500)
	for i := range r {
		r[i] = dispatch.Request{ID: fmt.Sprint(i), LatestPickup: 10}
	}
	ctx := &countdown{Context: context.Background()}
	ctx.left.Store(1 << 40)
	if _, err := dispatch.Greedy(ctx, g, 0, d, r); err != nil {
		t.Fatal(err)
	}
	if n := ctx.calls.Load(); n < int64(len(r)) {
		t.Fatalf("only %d cancellation checks for %d riders", n, len(r))
	}
}

// Closing the only road back splits a component; the new snapshot must notice
// and the old one must not.
func TestClosureUpdatesReachability(t *testing.T) {
	g, _ := dispatch.NewGraph(2, 1, []dispatch.Edge{{ID: 7, From: 0, To: 1, Millis: 5}, {ID: 8, From: 1, To: 0, Millis: 5}})
	closed, err := g.WithClosures(2, map[int]bool{8: true})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := closed.WithClosures(3, map[int]bool{8: false})
	if err != nil {
		t.Fatal(err)
	}
	d := []dispatch.Driver{{ID: "d", Node: 1}}
	r := []dispatch.Request{{ID: "r", Pickup: 1, Dropoff: 0, LatestPickup: 10}}
	for i, want := range []int{1, 0, 1} {
		snapshot := []*dispatch.Graph{g, closed, reopened}[i]
		got, err := dispatch.Solve(context.Background(), snapshot, 0, d, r)
		if err != nil || len(got.Matches) != want || got.GraphVersion != uint64(i+1) || got.FeasiblePairs != want {
			t.Fatalf("snapshot %d: %+v, %v", i+1, got, err)
		}
	}
}
