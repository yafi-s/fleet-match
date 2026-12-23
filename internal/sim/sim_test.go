package sim

import (
	"context"
	"reflect"
	"testing"

	"github.com/yafi-s/fleet-match/dispatch"
)

func small() Config {
	return Config{Side: 12, ArrivalsPerMinute: 6, Downtown: 0.7, MinPatience: minute, MaxPatience: 4 * minute,
		PickupDeadline: 8 * minute, Warmup: 5 * minute, Span: 40 * minute, Cool: 5 * minute}
}

var testPolicies = []Policy{
	{"instant", 0, dispatch.GreedyNearest},
	{"oldest", 0, dispatch.Greedy},
	{"greedy", 20_000, dispatch.GreedyNearest},
	{"batch", 20_000, dispatch.Solve},
}

// Every committed trip must be physically possible: the driver starts where the
// last trip ended, arrives by road, and no earlier than the previous drop-off.
func TestTripsArePhysical(t *testing.T) {
	ctx := context.Background()
	for seed := int64(1); seed <= 3; seed++ {
		w, err := NewWorld(ctx, small(), seed)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range testPolicies {
			fleet := w.Fleet(1)
			out, trips, err := Run(ctx, w, fleet, p)
			if err != nil {
				t.Fatal(err)
			}
			at, freeAt := append([]int(nil), w.starts[:fleet]...), make([]int64, fleet)
			riders := map[int]bool{}
			for _, trip := range trips {
				r := w.Riders[trip.Rider]
				toPickup, _ := w.Graph.Distances(ctx, at[trip.Driver])
				ride, _ := w.Graph.Distances(ctx, r.Pickup)
				if riders[trip.Rider] || trip.AssignedAt < freeAt[trip.Driver] || trip.AssignedAt < r.RequestedAt || trip.AssignedAt >= r.CancelAt ||
					trip.PickupAt != trip.AssignedAt+toPickup[r.Pickup] || trip.PickupAt > r.LatestPickup || trip.FinishAt != trip.PickupAt+ride[r.Dropoff] {
					t.Fatalf("%s seed %d: impossible trip %+v for %+v", p.Name, seed, trip, r)
				}
				if p.Window > 0 && trip.AssignedAt%p.Window != 0 {
					t.Fatalf("%s assigned off its clock: %+v", p.Name, trip)
				}
				riders[trip.Rider] = true
				at[trip.Driver], freeAt[trip.Driver] = r.Dropoff, trip.FinishAt
			}
			if out.Served == 0 || out.Served > out.Requests || out.OnTrip+out.ToPickup > 1.000001 {
				t.Fatalf("%s seed %d: %+v", p.Name, seed, out)
			}
		}
	}
}

func TestRunsAreDeterministic(t *testing.T) {
	ctx := context.Background()
	for _, p := range testPolicies {
		var first []Trip
		for i := 0; i < 2; i++ {
			w, err := NewWorld(ctx, small(), 9)
			if err != nil {
				t.Fatal(err)
			}
			_, trips, err := Run(ctx, w, w.Fleet(1), p)
			if err != nil {
				t.Fatal(err)
			}
			if i == 1 && !reflect.DeepEqual(first, trips) {
				t.Fatalf("%s: same seed, different trips", p.Name)
			}
			first = trips
		}
	}
}

// One driver, a 10 s road between two nodes, four riders; every number is by hand.
func TestHandWorkedTimeline(t *testing.T) {
	g, err := dispatch.NewGraph(2, 1, []dispatch.Edge{{ID: 0, From: 0, To: 1, Millis: 10_000}, {ID: 1, From: 1, To: 0, Millis: 10_000}})
	if err != nil {
		t.Fatal(err)
	}
	rider := func(id string, at, cancel int64, from, to int) Rider {
		return Rider{dispatch.Request{ID: id, Pickup: from, Dropoff: to, RequestedAt: at, LatestPickup: at + 60_000}, cancel}
	}
	w := &World{Config: Config{Span: 100_000}, Graph: g, starts: []int{0}, Riders: []Rider{
		rider("r0", 1_000, 30_000, 1, 0),  // driver leaves at 1 s, picks up at 11 s, done at 21 s
		rider("r1", 5_000, 20_000, 0, 1),  // cancels one second before the driver is free
		rider("r2", 15_000, 40_000, 1, 1), // taken at 21 s, picked up at 31 s
		rider("r3", 16_000, 32_000, 1, 0), // same pickup, but the ID tie goes to r2; taken at 31 s
	}}
	out, trips, err := Run(context.Background(), w, 1, Policy{"instant", 0, dispatch.GreedyNearest})
	if err != nil {
		t.Fatal(err)
	}
	want := []Trip{{0, 0, 1_000, 11_000, 21_000}, {0, 2, 21_000, 31_000, 31_000}, {0, 3, 31_000, 31_000, 41_000}}
	if !reflect.DeepEqual(trips, want) {
		t.Fatalf("got %+v", trips)
	}
	if out.Requests != 4 || out.Served != 3 || out.WaitP50 != 15 || out.WaitP95 != 16 || out.OnTrip != 0.2 || out.ToPickup != 0.2 {
		t.Fatalf("got %+v", out)
	}
	// A 25 s clock assigns r0 at 25 s and then loses r2 and r3 to cancellation.
	out, _, err = Run(context.Background(), w, 1, Policy{"greedy", 25_000, dispatch.GreedyNearest})
	if err != nil || out.Served != 1 {
		t.Fatalf("got %+v, %v", out, err)
	}
}

func TestRejectsBadInput(t *testing.T) {
	bad := small()
	bad.ArrivalsPerMinute = 0
	if _, err := NewWorld(context.Background(), bad, 1); err == nil {
		t.Fatal("zero arrival rate accepted")
	}
	w, err := NewWorld(context.Background(), small(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Run(context.Background(), w, 0, testPolicies[0]); err == nil {
		t.Fatal("empty fleet accepted")
	}
}
