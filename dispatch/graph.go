package dispatch

import (
	"context"
	"errors"
)

const infinity int64 = 1 << 60
const maxTime int64 = 1_000_000_000_000

const (
	maxNodes = 200_000
	maxEdges = 1_000_000
)

type Edge struct {
	ID     int
	From   int
	To     int
	Millis int64
	Closed bool
}
type arc struct {
	to   int32
	cost int32
}

// adjacency stores all arcs in one array; node u owns arcs[start[u]:start[u+1]].
type adjacency struct {
	start []int32
	arcs  []arc
}

func (a *adjacency) from(u int32) []arc { return a.arcs[a.start[u]:a.start[u+1]] }

// Graph owns a defensive copy of its edges and is immutable after construction.
type Graph struct {
	version uint64
	out, in adjacency
	edges   []Edge
	// component labels strongly connected components: nodes that share a label
	// can reach each other, which answers most reachability questions for free.
	component []int32
}

func NewGraph(nodes int, version uint64, edges []Edge) (*Graph, error) {
	if nodes < 1 || nodes > maxNodes || len(edges) > maxEdges {
		return nil, errors.New("graph size outside limits")
	}
	g := &Graph{version: version, edges: append([]Edge(nil), edges...)}
	ids := map[int]bool{}
	for _, e := range edges {
		if e.ID < 0 || ids[e.ID] || e.From < 0 || e.From >= nodes || e.To < 0 || e.To >= nodes || e.Millis < 0 || e.Millis > 1_000_000 {
			return nil, errors.New("invalid or duplicate edge")
		}
		ids[e.ID] = true
	}
	g.out = index(nodes, g.edges, func(e Edge) (int, int) { return e.From, e.To })
	g.in = index(nodes, g.edges, func(e Edge) (int, int) { return e.To, e.From })
	g.component = components(&g.out, nodes)
	return g, nil
}

func index(nodes int, edges []Edge, ends func(Edge) (from, to int)) adjacency {
	a := adjacency{start: make([]int32, nodes+1)}
	for _, e := range edges {
		if from, _ := ends(e); !e.Closed {
			a.start[from+1]++
		}
	}
	for u := 0; u < nodes; u++ {
		a.start[u+1] += a.start[u]
	}
	a.arcs = make([]arc, a.start[nodes])
	next := append([]int32(nil), a.start[:nodes]...)
	for _, e := range edges {
		if from, to := ends(e); !e.Closed {
			a.arcs[next[from]] = arc{int32(to), int32(e.Millis)}
			next[from]++
		}
	}
	return a
}

// components is Tarjan's algorithm with an explicit stack, because a long road
// would otherwise recurse once per node.
func components(a *adjacency, nodes int) []int32 {
	component := make([]int32, nodes)
	order := make([]int32, nodes) // visit order from 1; 0 is unvisited
	low := make([]int32, nodes)
	next := append([]int32(nil), a.start[:nodes]...)
	var path, open []int32
	var visited, found int32
	for root := range component {
		if order[root] != 0 {
			continue
		}
		path = append(path, int32(root))
		for len(path) > 0 {
			u := path[len(path)-1]
			if order[u] == 0 {
				visited++
				order[u], low[u] = visited, visited
				open = append(open, u)
			}
			if next[u] < a.start[u+1] {
				v := a.arcs[next[u]].to
				next[u]++
				if order[v] == 0 {
					path = append(path, v)
				} else if component[v] == 0 {
					low[u] = min(low[u], order[v])
				}
				continue
			}
			path = path[:len(path)-1]
			if len(path) > 0 {
				parent := path[len(path)-1]
				low[parent] = min(low[parent], low[u])
			}
			if low[u] == order[u] {
				found++
				for component[u] == 0 {
					v := open[len(open)-1]
					open = open[:len(open)-1]
					component[v] = found
				}
			}
		}
	}
	return component
}

func (g *Graph) nodes() int { return len(g.out.start) - 1 }

func (g *Graph) Version() uint64 { return g.version }

// WithClosures creates an independent snapshot; old routing queries keep their graph.
func (g *Graph) WithClosures(version uint64, closed map[int]bool) (*Graph, error) {
	if version <= g.version {
		return nil, errors.New("snapshot version must increase")
	}
	edges := append([]Edge(nil), g.edges...)
	seen := map[int]bool{}
	for i := range edges {
		if value, ok := closed[edges[i].ID]; ok {
			edges[i].Closed = value
			seen[edges[i].ID] = true
		}
	}
	if len(seen) != len(closed) {
		return nil, errors.New("unknown closure edge")
	}
	return NewGraph(g.nodes(), version, edges)
}

// Distances returns the travel time from source to every node.
func (g *Graph) Distances(ctx context.Context, source int) ([]int64, error) {
	if source < 0 || source >= g.nodes() {
		return nil, errors.New("invalid source node")
	}
	dist := make([]int64, g.nodes())
	for i := range dist {
		dist[i] = infinity
	}
	s := newSearch(g.nodes())
	s.start(source)
	for {
		if err := s.poll(ctx); err != nil {
			return nil, err
		}
		u, ok := s.settle(&g.out)
		if !ok {
			return dist, nil
		}
		dist[u.node] = u.distance
	}
}

func Reachable(distance int64) bool { return distance < infinity }
