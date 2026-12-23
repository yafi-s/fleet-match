// Package city generates the synthetic road grid and demand used by the
// simulator and the scaling benchmark. Nothing here is fitted to a real city.
package city

import (
	"fmt"
	"math"
	"math/rand"

	"github.com/yafi-s/fleet-match/dispatch"
)

const second = int64(1000)

// City is a Side x Side street grid. Ordinary blocks take 20-40 s, every fifth
// street is an arterial at half that, and the two directions of a street differ.
type City struct {
	Side  int
	Edges []dispatch.Edge
}

func New(rng *rand.Rand, side int) City {
	c := City{Side: side}
	add := func(from, to int, arterial bool) {
		ms := 20*second + rng.Int63n(20*second)
		if arterial {
			ms /= 2
		}
		c.Edges = append(c.Edges, dispatch.Edge{ID: len(c.Edges), From: from, To: to, Millis: ms})
	}
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			n := y*side + x
			if x+1 < side {
				add(n, n+1, y%5 == 0)
				add(n+1, n, y%5 == 0)
			}
			if y+1 < side {
				add(n, n+side, x%5 == 0)
				add(n+side, n, x%5 == 0)
			}
		}
	}
	return c
}

func (c City) Nodes() int { return c.Side * c.Side }

func (c City) Uniform(rng *rand.Rand) int { return rng.Intn(c.Nodes()) }

// Demand draws from the downtown hotspot with probability downtown, otherwise
// uniformly. The hotspot is a Gaussian whose deviation is an eighth of the side.
func (c City) Demand(rng *rand.Rand, downtown float64) int {
	if rng.Float64() >= downtown {
		return c.Uniform(rng)
	}
	axis := func() int {
		v := float64(c.Side)/2 + rng.NormFloat64()*float64(c.Side)/8
		return int(math.Max(0, math.Min(float64(c.Side-1), v)))
	}
	y := axis()
	return y*c.Side + axis()
}

// Batch draws one dispatch snapshot at time zero: uniformly placed idle drivers
// and downtown-heavy riders who accept a pickup within the given patience range.
func (c City) Batch(rng *rand.Rand, drivers, requests int, minWait, maxWait int64) ([]dispatch.Driver, []dispatch.Request) {
	ds := make([]dispatch.Driver, drivers)
	for i := range ds {
		ds[i] = dispatch.Driver{ID: ID('d', i), Node: c.Uniform(rng)}
	}
	rs := make([]dispatch.Request, requests)
	for i := range rs {
		rs[i] = dispatch.Request{ID: ID('r', i), Pickup: c.Demand(rng, 0.7), Dropoff: c.Uniform(rng), LatestPickup: minWait + rng.Int63n(maxWait-minWait+1)}
	}
	return ds, rs
}

// ID is zero padded so that lexical order is creation order.
func ID(kind byte, i int) string { return fmt.Sprintf("%c%06d", kind, i) }
