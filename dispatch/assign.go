package dispatch

import "context"

// assignment carries its own optimality certificate: rider and driver are dual
// prices that tests check against every pair (see checkCertificate).
type assignment struct {
	driverOf      []int32 // by request, -1 when unserved
	rider, driver []int64
	unserved      int64 // cost charged for leaving a rider unserved
}

// assign finds a maximum-cardinality, then minimum-cost, matching. The cost of a
// pair is its pickup time minus since[request], which must not be negative.
//
// Riders are inserted one at a time by successive shortest augmenting paths over
// reduced costs, the sparse form of the Jonker-Volgenant assignment algorithm.
// Each rider also has a private "unserved" exit. It costs more than any
// alternating path could save, so it is taken only when no augmenting path to a
// free driver exists. Each search stops at the first exit it reaches instead of
// exploring the whole network.
func assign(ctx context.Context, pairs [][]candidate, since []int64, drivers int) (assignment, error) {
	a := assignment{driverOf: unmatched(len(pairs)), rider: make([]int64, len(pairs)), driver: make([]int64, drivers)}
	var most int64
	for j, row := range pairs {
		for _, c := range row {
			most = max(most, c.pickup-since[j])
		}
	}
	// At most 1000 pairs of about 10^12 each, so far below infinity.
	a.unserved = most*int64(min(len(pairs), drivers)) + 1

	riderOf := unmatched(drivers)
	via := make([]int32, drivers) // rider from whom each driver was reached
	s := newSearch(drivers)
	var settled []item
	for root := range pairs {
		if err := ctx.Err(); err != nil {
			return a, err
		}
		s.epoch++ // at most 1000 riders, so this cannot wrap
		s.queue = s.queue[:0]
		settled = settled[:0]

		// The cheapest exit so far: a free driver, or leaving exitRider unserved.
		exit, exitDriver, exitRider := infinity, int32(-1), int32(-1)
		scan := func(rider int32, base int64) {
			base -= a.rider[rider]
			if d := base + a.unserved; d < exit {
				exit, exitDriver, exitRider = d, -1, rider
			}
			for _, c := range pairs[rider] {
				d := base + c.pickup - since[rider] - a.driver[c.driver]
				if d >= exit || d >= s.at(c.driver) {
					continue
				}
				via[c.driver] = rider
				if riderOf[c.driver] < 0 {
					exit, exitDriver, exitRider = d, c.driver, rider
				} else {
					s.reach(c.driver, d)
				}
			}
		}
		scan(int32(root), 0)
		for s.frontier() < exit {
			if err := s.poll(ctx); err != nil {
				return a, err
			}
			u := s.queue.pop()
			if u.distance != s.dist[u.node] {
				continue
			}
			settled = append(settled, u)
			scan(riderOf[u.node], u.distance)
		}

		// Reprice what was settled so that reduced costs stay nonnegative and are
		// zero along the path, then flip the path.
		a.rider[root] += exit
		for _, u := range settled {
			a.driver[u.node] -= exit - u.distance
			a.rider[riderOf[u.node]] += exit - u.distance
		}
		for rider, driver := exitRider, exitDriver; ; {
			previous := a.driverOf[rider]
			a.driverOf[rider] = driver
			if driver >= 0 {
				riderOf[driver] = rider
			}
			if rider == int32(root) {
				break
			}
			rider, driver = via[previous], previous
		}
	}
	return a, nil
}
