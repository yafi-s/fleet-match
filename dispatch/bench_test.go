package dispatch_test

import (
	"math/rand"
	"testing"

	"github.com/yafi-s/fleet-match/dispatch"
	"github.com/yafi-s/fleet-match/internal/city"
	"github.com/yafi-s/fleet-match/internal/reference"
)

// Building a snapshot also indexes reverse arcs and components, and closures
// rebuild all of it, so this cost is paid once per road update.
func BenchmarkSnapshot(b *testing.B) {
	c := city.New(rand.New(rand.NewSource(1)), 100)
	b.Run("after", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := dispatch.NewGraph(c.Nodes(), 1, c.Edges); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("before", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := reference.NewGraph(c.Nodes(), 1, c.Edges); err != nil {
				b.Fatal(err)
			}
		}
	})
}
