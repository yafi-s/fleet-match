package dispatch

import (
	"context"
	"math/rand"
	"testing"
)

// checkCertificate proves an assignment optimal by linear-programming duality,
// without a second solver: the prices never exceed the cost of any pair, and are
// exactly tight on what was chosen.
func checkCertificate(t *testing.T, pairs [][]candidate, since []int64, a assignment) {
	t.Helper()
	served := make([]int, len(a.driver))
	for j, row := range pairs {
		if a.rider[j] > a.unserved || (a.driverOf[j] < 0 && a.rider[j] != a.unserved) {
			t.Fatalf("rider %d: price %d against unserved cost %d", j, a.rider[j], a.unserved)
		}
		found := a.driverOf[j] < 0
		for _, c := range row {
			slack := c.pickup - since[j] - a.rider[j] - a.driver[c.driver]
			if slack < 0 {
				t.Fatalf("rider %d, driver %d: reduced cost %d", j, c.driver, slack)
			}
			if c.driver == a.driverOf[j] {
				found = true
				served[c.driver]++
				if slack != 0 {
					t.Fatalf("rider %d: chosen pair has reduced cost %d", j, slack)
				}
			}
		}
		if !found {
			t.Fatalf("rider %d got an infeasible driver", j)
		}
	}
	for i, n := range served {
		if n > 1 || a.driver[i] > 0 || (n == 0 && a.driver[i] != 0) {
			t.Fatalf("driver %d: used %d times at price %d", i, n, a.driver[i])
		}
	}
}

func TestAssignmentCertificates(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for _, c := range []struct {
		name            string
		riders, drivers int
		density         float64
		spread          int64
	}{
		{"dense ties", 300, 300, 1, 3},
		{"all zero", 200, 150, 1, 1},
		{"scarce", 1000, 100, 0.3, 500_000},
		{"surplus", 100, 1000, 0.3, 500_000},
		{"sparse", 1000, 1000, 0.004, 500_000},
		{"largest legal times", 400, 400, 0.5, maxTime},
		{"empty", 0, 0, 1, 1},
	} {
		pairs, since := make([][]candidate, c.riders), make([]int64, c.riders)
		for j := range pairs {
			for i := 0; i < c.drivers; i++ {
				if rng.Float64() < c.density {
					pairs[j] = append(pairs[j], candidate{int32(i), rng.Int63n(c.spread)})
				}
			}
		}
		a, err := assign(context.Background(), pairs, since, c.drivers)
		if err != nil {
			t.Fatal(c.name, err)
		}
		checkCertificate(t, pairs, since, a)
	}
}

func TestComponentsAndPointToPointRouting(t *testing.T) {
	ctx := context.Background()
	rng := rand.New(rand.NewSource(5))
	for trial := 0; trial < 300; trial++ {
		n := 1 + rng.Intn(14)
		edges := make([]Edge, rng.Intn(3*n))
		for i := range edges {
			edges[i] = Edge{ID: i, From: rng.Intn(n), To: rng.Intn(n), Millis: rng.Int63n(6), Closed: rng.Intn(6) == 0}
		}
		g, err := NewGraph(n, 1, edges)
		if err != nil {
			t.Fatal(err)
		}
		all := make([][]int64, n)
		for u := range all {
			all[u], _ = g.Distances(ctx, u)
		}
		forward, backward := newSearch(n), newSearch(n)
		for u := range all {
			for v := range all {
				d, err := between(ctx, g, forward, backward, u, v)
				if err != nil || d != all[u][v] {
					t.Fatalf("trial %d: %d->%d is %d, want %d (%v)", trial, u, v, d, all[u][v], err)
				}
				if (g.component[u] == g.component[v]) != (Reachable(all[u][v]) && Reachable(all[v][u])) {
					t.Fatalf("trial %d: wrong component for %d and %d", trial, u, v)
				}
			}
		}
	}
}

func TestSearchEpochWrap(t *testing.T) {
	g, _ := NewGraph(3, 1, []Edge{{ID: 0, From: 0, To: 1, Millis: 4}})
	s := newSearch(3)
	s.start(2)
	s.stamp[1], s.dist[1] = 1, 0 // stale label from the epoch that comes back
	s.epoch = 1<<32 - 1
	s.start(0)
	for {
		if _, ok := s.settle(&g.out); !ok {
			break
		}
	}
	if s.at(1) != 4 || Reachable(s.at(2)) {
		t.Fatalf("stale labels survived: %d %d", s.at(1), s.at(2))
	}
}
