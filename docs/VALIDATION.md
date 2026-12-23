# Validation record

## Current solver and simulator

Local run on 2026-12-23, Linux, Go 1.27.5: `gofmt`, `go vet` and `go test -race`
passed, and `FuzzSolverMatchesOriginal` ran 109,444 inputs in 60 s without a
mismatch. CI results for this revision are not recorded here.

- 2,000 random batches per test run against the original solver: same riders served,
  total wait and feasible pairs, with every match rechecked by the original router.
  Inputs include ties, zero-cost cycles, closures, unreachable nodes and busy drivers.
- Duality certificates on batches up to 1,000 × 1,000 and at the largest legal times.
- Point-to-point routes and components against full Dijkstra on 300 random graphs.
- Cancellation forced at every context check in each solver entry point.
- Simulated trips replayed for physical consistency, and one timeline worked by hand.

## Original implementation

Implementation commit: `a7e0a253a064d3003307c45c8a386a5357f2129b`.

[GitHub CI run](https://github.com/yafi-s/fleet-match/actions/runs/33942495110)
completed successfully on 2026-09-05 UTC on Go 1.23.x and 1.27.x. Each job checked
formatting, ran `go vet`, ran tests under the race detector, built both commands,
executed the JSON example, and ran the three-seed comparison experiment.

Local tests passed on Apple M2 with Go 1.27.1. The dispatch package reported 94.4%
statement coverage; command entrypoints are not included in that coverage figure.
Separate local CLI checks passed for a valid example, unknown JSON fields, trailing
documents, a payload exceeding 32 MiB, and malformed JSON.

Correctness checks include an exhaustive assignment oracle for 400 small random
batches, a Floyd–Warshall routing oracle for 100 random graphs, permutation
invariance, cancellation, deadline and availability boundaries, unreachable
dropoffs, and concurrent readers of immutable closure snapshots.
