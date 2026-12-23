package dispatch

import "context"

type item struct {
	distance int64
	node     int32
}

func (a item) before(b item) bool {
	return a.distance < b.distance || (a.distance == b.distance && a.node < b.node)
}

// queue is a binary min-heap. container/heap boxes every item in an interface,
// which was a third of routing time in the profile that motivated this file.
type queue []item

func (q *queue) push(x item) {
	h := append(*q, x)
	i := len(h) - 1
	for i > 0 {
		parent := (i - 1) / 2
		if !x.before(h[parent]) {
			break
		}
		h[i] = h[parent]
		i = parent
	}
	h[i] = x
	*q = h
}

func (q *queue) pop() item {
	h := *q
	top, x := h[0], h[len(h)-1]
	h = h[:len(h)-1]
	*q = h
	if len(h) == 0 {
		return top
	}
	i := 0
	for {
		child := 2*i + 1
		if child >= len(h) {
			break
		}
		if child+1 < len(h) && h[child+1].before(h[child]) {
			child++
		}
		if !h[child].before(x) {
			break
		}
		h[i] = h[child]
		i = child
	}
	h[i] = x
	return top
}

// search is a resumable Dijkstra whose arrays are reused between sources. An
// entry of dist is meaningful only when its stamp matches the current epoch, so
// starting again costs O(1) rather than O(nodes).
type search struct {
	dist  []int64
	stamp []uint32
	epoch uint32
	queue queue
	ticks uint32
}

func newSearch(nodes int) *search {
	return &search{dist: make([]int64, nodes), stamp: make([]uint32, nodes)}
}

func (s *search) start(source int) {
	s.epoch++
	if s.epoch == 0 { // wrapped: old stamps could look current
		clear(s.stamp)
		s.epoch = 1
	}
	s.queue = s.queue[:0]
	s.reach(int32(source), 0)
}

func (s *search) reach(node int32, distance int64) {
	s.dist[node], s.stamp[node] = distance, s.epoch
	s.queue.push(item{distance, node})
}

// at returns the best distance found so far, settled or not.
func (s *search) at(node int32) int64 {
	if s.stamp[node] != s.epoch {
		return infinity
	}
	return s.dist[node]
}

// frontier is a lower bound on the distance of every node not yet settled.
func (s *search) frontier() int64 {
	if len(s.queue) == 0 {
		return infinity
	}
	return s.queue[0].distance
}

// settle finalizes and expands the next nearest node.
func (s *search) settle(a *adjacency) (item, bool) {
	for len(s.queue) > 0 {
		u := s.queue.pop()
		if u.distance != s.dist[u.node] {
			continue
		}
		for _, e := range a.from(u.node) {
			if next := u.distance + int64(e.cost); next < s.at(e.to) {
				s.reach(e.to, next)
			}
		}
		return u, true
	}
	return item{}, false
}

// poll checks for cancellation once every 256 calls, including the first.
func (s *search) poll(ctx context.Context) error {
	s.ticks++
	if s.ticks&255 != 1 {
		return nil
	}
	return ctx.Err()
}

// between returns one shortest travel time by growing a forward search from the
// source and a backward search from the target until they cannot improve.
func between(ctx context.Context, g *Graph, forward, backward *search, from, to int) (int64, error) {
	forward.start(from)
	backward.start(to)
	best := infinity
	for {
		if err := forward.poll(ctx); err != nil {
			return 0, err
		}
		f, b := forward.frontier(), backward.frontier()
		if f+b >= best || f == infinity || b == infinity {
			return best, nil
		}
		side, other, arcs := forward, backward, &g.out
		if b < f {
			side, other, arcs = backward, forward, &g.in
		}
		// When f+b exceeds the true distance, some arc x->y of a shortest path
		// has x settled forward and y settled backward. Whichever settles second
		// was already labelled by the other side, so this check sees the path.
		u, ok := side.settle(arcs)
		if !ok {
			continue
		}
		best = min(best, u.distance+other.at(u.node))
	}
}
