# Routing, feasibility, and assignment

For each driver, routing computes travel times from its current node. Requests
sharing a pickup node share one routing query for their trip durations. A pair is
feasible only when both the pickup and dropoff are reachable, and
`max(now, driver.available_at) + pickup_travel <= request.latest_pickup`.
Edge weights are static throughout a snapshot; route cost is not reevaluated at
future departure times. Wait cost is pickup time minus the original request time.

## Finding feasible pairs

Drivers and pickups are grouped by node. One Dijkstra runs per distinct node on
whichever side has fewer, forward from drivers or backward from pickups. It stops
once the distance exceeds the latest useful arrival, or once every node on the
other side is settled. Both stops are exact: a pair beyond either is infeasible.

Whether a rider can reach the dropoff is needed before matching, but how long it
takes is not. Strongly connected components, computed with the snapshot, answer
the first question for ordinary road graphs. Durations come from a bidirectional
search after matching, only for served riders, spread over `GOMAXPROCS` goroutines.
Riders whose endpoints lie in different components are routed before matching.

## Assignment

Riders are inserted one at a time. Each insertion finds a shortest augmenting path
over reduced costs `cost - rider price - driver price`, ending at a free driver or
at an "unserved" exit whose cost, `min(D,R) * max cost + 1`, exceeds anything an
alternating path could save. That makes cardinality strictly dominate cost. The
search stops at the first exit; only settled nodes are repriced. Drivers may be
reassigned along the path, which the greedy dead-end example depends on.

The final prices are a proof of optimality: no pair has negative reduced cost,
chosen pairs have zero, free drivers have price zero and unserved riders sit at the
unserved cost. Tests check this directly, so large instances need no second solver.

`MinWait` costs a pair at pickup minus request time; `MinTravel` at pickup minus
now. For a fixed set of riders the two differ by a constant. They diverge only in
*whom* to serve: under `MinWait` an old rider costs more than a new one at the same
distance, so scarcity makes dispatch last-in, first-out. Neither prices the future:
both serve as many riders as possible now, however far the driver must go.

## Cost and limits

Routing visits only nodes within the deadline radius, so its cost follows local
density rather than graph size. Trip routing still grows with the graph and
dominates large ones. Assignment is `O(R * F log D)` at worst, with `F` feasible
pairs, and usually far less because searches stop early. When every driver can
serve every rider nothing is pruned and the gain is smallest (`loose` in the
[benchmarks](BENCHMARKS.md)). A closure update rebuilds every index, linear in the graph.

The API limits graphs to 200,000 nodes and 1,000,000 edges, and batches to 1,000
drivers and 1,000 requests. Per-edge time is at most 1,000,000 ms and timestamps are
bounded at 10^12 ms, so the largest price is about 10^15, far below the 2^60
infinity sentinel. The CLI caps JSON at 32 MiB, which is the tighter limit there,
and gives optimization a 30-second deadline.

## Snapshots and objectives

Graphs defensively copy input edges. `WithClosures` copies the prior snapshot and
rejects reused/non-increasing versions or unknown edge IDs. Readers of the old
snapshot observe its unchanged travel times. The returned version is provenance,
not optimistic-concurrency enforcement: an application must reject/recompute an
assignment if the authoritative graph or driver versions have changed. Versions
increase only along one chain: two updates derived from the same snapshot can both
be version 2 with different roads, so a single writer must own the sequence.

The model has no fairness objective. Pickup deadlines supply per-request bounds,
but minimizing aggregate wait can prefer one distribution of delays over another.
Fairness, reservation penalties, and unserved-request costs need explicit product
objectives and new reference tests, not hidden score adjustments.
