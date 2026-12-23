# fleet-match

[![ci](https://github.com/yafi-s/fleet-match/actions/workflows/ci.yml/badge.svg)](https://github.com/yafi-s/fleet-match/actions/workflows/ci.yml)

**Road-network-aware batch dispatch with a provable optimization objective, in Go.**

Fleet-match computes pickup feasibility on a directed road graph, respects driver
availability and rider deadlines, then finds a maximum-cardinality assignment with
minimum total pickup wait. A greedy nearest-driver baseline makes the cost of local
decisions visible. Immutable road snapshots keep closure updates separate from
in-flight routing queries.

**Does batching beat a good greedy dispatcher? On this workload, only near balance.**
A rolling simulator replays two hours of seeded synthetic demand (10 seeds, 700
runs) against a greedy that matches the closest driver and rider at every event:

| Drivers vs load | Instant greedy, served | Batch every 30 s, served | Pickup wait p95 | Drive to pickup |
| --- | ---: | ---: | ---: | ---: |
| Scarce (0.8×) | **55.6%** | 54.4% | 405 s → 405 s | 150 s → 145 s |
| Tight (1.25×) | **82.6%** | 81.7% | 438 s → 428 s | 187 s → 178 s |
| Near balance (1.5×) | 93.6% | **94.5%** (+0.4 to +2.0 points by seed) | 468 s → 432 s | 221 s → 197 s |
| Surplus (2×) | 100.0% | 100.0% | 360 s → 365 s | 203 s → 182 s |

The batch column uses `MinTravel`; waits and drives are for served riders. Batching
shortens the average drive to the pickup, but when drivers are short the window
costs more rides than better matches win back. The simulator also exposed a flaw in
this project's original objective, still the default: up to 1.25× supply it serves
0.9 to 2.2 points fewer riders than `MinTravel` at the same window.
[All windows and policies](docs/BENCHMARKS.md).

**Scale.** A 1,000 × 1,000 batch on a 10,000-node graph solves in 222 to
292 ms (p50 over three runs), down from 5.9 to 6.4 s, with the same riders served and the same total wait as the original
solver in every compared batch. Correctness rests on an exhaustive oracle, the
original solver as a differential oracle, and linear-programming duality
certificates.

Relevant to marketplace optimization and geospatial infrastructure at companies
such as Uber. Built with AI assistance; no affiliation, proprietary data, or
production marketplace performance is claimed.

## Run

Go 1.23+, no external modules.

```sh
go test -race ./...
go vet ./...
go run ./cmd/fleet-match < examples/batch.json
go run ./cmd/simulate > runs.jsonl   # policy comparison, about 5 minutes, deterministic
go run ./cmd/scale                   # solve time before and after, about 5 minutes
go run ./cmd/experiment              # three static batches
```

The JSON CLI accepts a directed graph, snapshot version, simulation time, drivers,
and ride requests. All times and edge costs use integer milliseconds. Output
includes assignments, pickup/finish times, unassigned request IDs, graph version,
and solver work counts. Unknown JSON fields, invalid nodes, negative edge weights,
duplicate entity IDs, oversized input, and malformed batches are rejected.
`-objective travel` selects the objective recommended for rolling use (below).

## Why batching changes the answer

In the included five-node example, driver `d1` can serve either request, but `d2`
cannot reach `r2` before its deadline. Greedy gives nearby `r1` to `d1` and strands
`r2`. Batch matching assigns `d2 → r1` and `d1 → r2`, serving both.

```mermaid
flowchart LR
    Snapshot[Immutable road snapshot] --> Routes[Directed shortest paths]
    Availability[Availability and pickup deadlines] --> Feasible[Feasible driver-rider pairs]
    Routes --> Feasible
    Feasible --> Flow[Min-cost maximum flow]
    Flow --> Dispatch[Assignments with snapshot version]
```

| Concern | Mechanism |
| --- | --- |
| Roads rather than straight-line distance | Dijkstra over directed, nonnegative travel-time edges |
| Large graphs | Searches stop at the pickup deadline and start from the scarcer side; trips are routed only for riders who are served |
| Assignment quality | Maximum cardinality first, then minimum total wait (`MinWait`) or minimum total travel (`MinTravel`) |
| Efficient residual search | Sparse successive shortest augmenting paths with dual prices, stopping at the first exit |
| Road changes | Copy-on-update closure snapshots with increasing versions |
| Deterministic ties | Sorted entity IDs and stable heap ordering |
| Bounded work | Input limits, bounded routing-vector retention, context cancellation |

[Design and complexity](docs/DESIGN.md) · [Measured tradeoffs](docs/BENCHMARKS.md)
· [Oracle tests](dispatch/oracle_test.go) · [Review guide](docs/REVIEW.md)

## Scope

One driver receives at most one request in a batch. This is a snapshot optimizer,
not a live dispatch service: applying assignments atomically against changing
driver state requires an external version check/transaction. There is no pooled
ride insertion, demand prediction, pricing, demographic data, learned ETA model,
traffic-dependent edge timing, or service-area fairness policy. A driver may be
reserved until its future availability time if the pickup deadline permits it.

`MinWait`, the default, counts the time a rider has already waited as cost, so when
drivers are scarce it serves whoever asked most recently. Within one batch of
simultaneous requests that is invisible; in a rolling system use `MinTravel`.

Maximizing served riders can increase total wait compared with serving fewer
riders. Minimum total wait also does not minimize the worst individual's wait.
Those are deliberate, visible objective choices.

Uber's public [marketplace matching explanation](https://www.uber.com/us/en/marketplace/matching/)
describes the motivation for batching nearby riders and drivers. Fleet-match is
an independent, simplified implementation with its own objective and tests.

MIT licensed. Companion project: [motion-guard](https://github.com/yafi-s/motion-guard).
