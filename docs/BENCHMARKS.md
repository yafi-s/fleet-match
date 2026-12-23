# Benchmarks

Everything here is synthetic. No road, trip or driver data comes from a real city.

## Rolling dispatch

`go run ./cmd/simulate > runs.jsonl` writes one row per run and prints the table
below. It reads no clock, so a rerun is byte-identical. Raw rows:
[simulate-10seeds.jsonl](benchmarks/simulate-10seeds.jsonl) (700 runs).

**Setup.** A 40 × 40 street grid with 20-40 s blocks and faster arterials. Riders
arrive as a Poisson process at 20 per minute; 70% of pickups come from a downtown
hotspot while drop-offs are uniform, so drivers drain away from demand. An
unassigned rider cancels after 1 to 5 minutes, and no pickup is later than 10
minutes after the request. Drivers reappear at the drop-off. After a 30-minute
warm-up, two hours are measured. Supply is drivers divided by arrival rate times
mean trip time: at 1.0 the fleet could only just cope if pickups took no time.

**Policies.** `instant-nearest` commits the closest driver and rider at every
arrival and every drop-off; it is the baseline. `instant-oldest` serves the longest
waiting rider first. The rest run on a clock: `greedy` is `instant-nearest` held to
the same window, which separates the effect of waiting from the effect of
optimizing. `batch-wait` and `batch-travel` are the solver with each objective.
Every policy replays the same demand per seed. Only idle drivers are offered.

**Findings.**

- Drivers scarce or tight (0.8 to 1.25): no window beats `instant-nearest`. At 5 s
  `batch-travel` ties it within noise; at 60 s it loses 2.1 to 2.4 points. A driver
  who frees up faces a queue, so there is little to optimize and waiting idles them.
- Near balance (1.5): `batch-travel` at 15 or 30 s serves about 1 point more, ahead
  on all 10 seeds, and p95 wait falls from 468 s to 432-441 s.
- Surplus (2.0): everyone is served regardless. A 60 s window cuts the drive to
  pickup from 203 s to 173 s but raises p95 wait from 360 s to 381 s.
- At equal windows the solver beats greedy mostly in the tail: at 30 s its p95 wait
  is 14 to 49 s lower, while served rate differs by 0.0 to 0.6 points.
- `batch-wait`, the original objective, serves 0.9 to 2.2 points fewer riders than
  `batch-travel` at supply 0.8 to 1.25, on 119 of 120 paired runs. It counts time
  already waited as cost and so favours the newest riders. Its lower p50 and p95 are
  over the riders it chose to serve, not an improvement for riders overall.

Wait and drive columns are means over seeds of each run's statistic for served
riders, so compare them directly only where served rates match.

| Supply | Policy | Window | Served | vs instant-nearest, points (min..max over seeds) | Wait p50 | Wait p95 | Drive to pickup | On trip | To pickup |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 0.80 | instant-nearest | event | 55.6% | +0.0 (+0.0..+0.0) | 202 s | 405 s | 150 s | 72.0% | 28.0% |
| 0.80 | instant-oldest | event | 45.3% | -10.3 (-11.1..-9.4) | 488 s | 590 s | 288 s | 56.1% | 43.9% |
| 0.80 | greedy | 5 s | 55.2% | -0.4 (-1.5..+0.1) | 201 s | 408 s | 149 s | 71.8% | 27.7% |
| 0.80 | batch-wait | 5 s | 53.9% | -1.7 (-2.6..-0.9) | 188 s | 368 s | 167 s | 69.3% | 30.2% |
| 0.80 | batch-travel | 5 s | 55.6% | -0.0 (-0.7..+0.5) | 202 s | 408 s | 149 s | 71.8% | 27.7% |
| 0.80 | greedy | 15 s | 55.0% | -0.6 (-1.2..-0.2) | 200 s | 411 s | 149 s | 71.2% | 27.4% |
| 0.80 | batch-wait | 15 s | 53.7% | -1.9 (-3.0..-1.3) | 188 s | 371 s | 165 s | 68.9% | 29.8% |
| 0.80 | batch-travel | 15 s | 55.1% | -0.5 (-1.2..+0.5) | 200 s | 402 s | 147 s | 71.4% | 27.2% |
| 0.80 | greedy | 30 s | 54.5% | -1.1 (-1.6..-0.3) | 195 s | 418 s | 146 s | 70.5% | 26.8% |
| 0.80 | batch-wait | 30 s | 53.2% | -2.4 (-3.3..-1.8) | 184 s | 361 s | 160 s | 68.6% | 28.8% |
| 0.80 | batch-travel | 30 s | 54.4% | -1.2 (-1.9..-0.6) | 198 s | 405 s | 145 s | 70.7% | 26.6% |
| 0.80 | greedy | 60 s | 52.9% | -2.7 (-3.5..-2.3) | 197 s | 426 s | 145 s | 68.8% | 25.9% |
| 0.80 | batch-wait | 60 s | 52.4% | -3.2 (-4.2..-2.4) | 182 s | 367 s | 156 s | 67.3% | 27.5% |
| 0.80 | batch-travel | 60 s | 53.3% | -2.3 (-3.3..-1.6) | 199 s | 404 s | 142 s | 69.2% | 25.5% |
| 1.00 | instant-nearest | event | 68.2% | +0.0 (+0.0..+0.0) | 207 s | 418 s | 165 s | 69.7% | 30.3% |
| 1.00 | instant-oldest | event | 55.5% | -12.7 (-13.2..-11.9) | 479 s | 588 s | 300 s | 55.2% | 44.8% |
| 1.00 | greedy | 5 s | 67.9% | -0.2 (-0.6..+0.3) | 206 s | 424 s | 164 s | 69.6% | 30.0% |
| 1.00 | batch-wait | 5 s | 66.1% | -2.1 (-3.1..-1.3) | 198 s | 392 s | 181 s | 67.3% | 32.3% |
| 1.00 | batch-travel | 5 s | 68.1% | -0.1 (-0.8..+0.6) | 206 s | 420 s | 164 s | 69.5% | 30.0% |
| 1.00 | greedy | 15 s | 67.4% | -0.8 (-1.8..-0.3) | 203 s | 426 s | 163 s | 69.0% | 29.6% |
| 1.00 | batch-wait | 15 s | 66.1% | -2.1 (-2.6..-1.2) | 196 s | 389 s | 177 s | 67.2% | 31.5% |
| 1.00 | batch-travel | 15 s | 67.6% | -0.6 (-1.2..+0.0) | 206 s | 418 s | 162 s | 69.2% | 29.4% |
| 1.00 | greedy | 30 s | 66.8% | -1.4 (-1.8..-0.8) | 201 s | 434 s | 161 s | 68.5% | 28.8% |
| 1.00 | batch-wait | 30 s | 65.6% | -2.5 (-3.4..-1.4) | 193 s | 383 s | 172 s | 66.9% | 30.4% |
| 1.00 | batch-travel | 30 s | 67.2% | -0.9 (-1.6..-0.5) | 204 s | 413 s | 159 s | 68.6% | 28.7% |
| 1.00 | greedy | 60 s | 65.2% | -3.0 (-3.6..-2.3) | 199 s | 456 s | 159 s | 66.8% | 27.9% |
| 1.00 | batch-wait | 60 s | 64.7% | -3.5 (-4.2..-3.0) | 191 s | 385 s | 165 s | 66.1% | 28.7% |
| 1.00 | batch-travel | 60 s | 65.7% | -2.4 (-3.3..-1.8) | 204 s | 412 s | 154 s | 67.4% | 27.3% |
| 1.25 | instant-nearest | event | 82.6% | +0.0 (+0.0..+0.0) | 218 s | 438 s | 187 s | 66.7% | 33.3% |
| 1.25 | instant-oldest | event | 68.3% | -14.3 (-15.0..-13.6) | 456 s | 585 s | 311 s | 54.3% | 45.7% |
| 1.25 | greedy | 5 s | 82.5% | -0.2 (-0.7..+0.5) | 215 s | 445 s | 186 s | 66.6% | 33.0% |
| 1.25 | batch-wait | 5 s | 80.2% | -2.4 (-3.4..-1.8) | 213 s | 424 s | 201 s | 64.8% | 34.7% |
| 1.25 | batch-travel | 5 s | 82.4% | -0.2 (-1.3..+0.5) | 217 s | 435 s | 186 s | 66.6% | 33.0% |
| 1.25 | greedy | 15 s | 81.9% | -0.7 (-1.3..-0.1) | 212 s | 449 s | 184 s | 66.2% | 32.5% |
| 1.25 | batch-wait | 15 s | 80.2% | -2.4 (-3.5..-1.4) | 210 s | 417 s | 195 s | 64.9% | 33.7% |
| 1.25 | batch-travel | 15 s | 82.2% | -0.5 (-1.0..+0.2) | 214 s | 436 s | 182 s | 66.5% | 32.2% |
| 1.25 | greedy | 30 s | 81.4% | -1.3 (-1.9..-0.7) | 206 s | 465 s | 180 s | 65.8% | 31.6% |
| 1.25 | batch-wait | 30 s | 80.2% | -2.4 (-3.1..-1.8) | 205 s | 414 s | 188 s | 64.9% | 32.5% |
| 1.25 | batch-travel | 30 s | 81.7% | -0.9 (-1.6..-0.6) | 212 s | 428 s | 178 s | 66.1% | 31.3% |
| 1.25 | greedy | 60 s | 79.8% | -2.9 (-3.2..-2.2) | 201 s | 482 s | 175 s | 64.7% | 30.0% |
| 1.25 | batch-wait | 60 s | 79.6% | -3.0 (-3.8..-2.6) | 202 s | 411 s | 177 s | 64.3% | 30.4% |
| 1.25 | batch-travel | 60 s | 80.6% | -2.1 (-2.6..-1.8) | 211 s | 431 s | 171 s | 65.1% | 29.6% |
| 1.50 | instant-nearest | event | 93.6% | +0.0 (+0.0..+0.0) | 235 s | 468 s | 221 s | 62.4% | 37.1% |
| 1.50 | instant-oldest | event | 80.6% | -13.0 (-13.8..-12.1) | 438 s | 582 s | 323 s | 53.4% | 46.6% |
| 1.50 | greedy | 5 s | 94.1% | +0.5 (-0.0..+1.5) | 228 s | 462 s | 215 s | 62.6% | 36.4% |
| 1.50 | batch-wait | 5 s | 92.5% | -1.0 (-1.6..-0.1) | 230 s | 456 s | 224 s | 61.7% | 37.2% |
| 1.50 | batch-travel | 5 s | 94.2% | +0.6 (-0.2..+1.5) | 229 s | 453 s | 214 s | 62.7% | 36.2% |
| 1.50 | greedy | 15 s | 94.2% | +0.7 (-0.0..+1.4) | 218 s | 469 s | 208 s | 62.8% | 35.1% |
| 1.50 | batch-wait | 15 s | 93.3% | -0.3 (-1.1..+0.8) | 221 s | 441 s | 213 s | 62.1% | 35.7% |
| 1.50 | batch-travel | 15 s | 94.5% | +0.9 (+0.4..+1.4) | 221 s | 441 s | 207 s | 62.9% | 35.0% |
| 1.50 | greedy | 30 s | 94.0% | +0.4 (-0.4..+1.1) | 209 s | 480 s | 201 s | 62.6% | 33.9% |
| 1.50 | batch-wait | 30 s | 93.8% | +0.2 (-0.7..+1.2) | 212 s | 423 s | 201 s | 62.4% | 33.7% |
| 1.50 | batch-travel | 30 s | 94.5% | +1.0 (+0.4..+2.0) | 215 s | 432 s | 197 s | 62.9% | 33.3% |
| 1.50 | greedy | 60 s | 93.0% | -0.5 (-1.2..+0.3) | 204 s | 495 s | 191 s | 61.9% | 31.8% |
| 1.50 | batch-wait | 60 s | 93.2% | -0.3 (-1.4..+0.7) | 210 s | 427 s | 187 s | 62.1% | 31.3% |
| 1.50 | batch-travel | 60 s | 93.9% | +0.3 (-0.5..+1.1) | 212 s | 433 s | 184 s | 62.5% | 31.1% |
| 2.00 | instant-nearest | event | 100.0% | +0.0 (+0.0..+0.0) | 203 s | 360 s | 203 s | 49.7% | 27.2% |
| 2.00 | instant-oldest | event | 100.0% | +0.0 (+0.0..+0.0) | 203 s | 360 s | 203 s | 49.7% | 27.2% |
| 2.00 | greedy | 5 s | 100.0% | +0.0 (+0.0..+0.0) | 198 s | 367 s | 198 s | 49.8% | 26.6% |
| 2.00 | batch-wait | 5 s | 100.0% | +0.0 (+0.0..+0.0) | 199 s | 359 s | 197 s | 49.7% | 26.4% |
| 2.00 | batch-travel | 5 s | 100.0% | +0.0 (+0.0..+0.0) | 199 s | 359 s | 197 s | 49.7% | 26.4% |
| 2.00 | greedy | 15 s | 100.0% | +0.0 (+0.0..+0.0) | 194 s | 381 s | 193 s | 49.7% | 25.9% |
| 2.00 | batch-wait | 15 s | 100.0% | +0.0 (+0.0..+0.0) | 195 s | 359 s | 190 s | 49.7% | 25.5% |
| 2.00 | batch-travel | 15 s | 100.0% | +0.0 (+0.0..+0.0) | 195 s | 359 s | 190 s | 49.7% | 25.5% |
| 2.00 | greedy | 30 s | 100.0% | -0.0 (-0.0..+0.0) | 190 s | 400 s | 188 s | 49.7% | 25.2% |
| 2.00 | batch-wait | 30 s | 100.0% | +0.0 (+0.0..+0.0) | 192 s | 365 s | 182 s | 49.7% | 24.3% |
| 2.00 | batch-travel | 30 s | 100.0% | +0.0 (+0.0..+0.0) | 192 s | 365 s | 182 s | 49.7% | 24.3% |
| 2.00 | greedy | 60 s | 100.0% | -0.0 (-0.1..+0.0) | 190 s | 438 s | 183 s | 49.7% | 24.5% |
| 2.00 | batch-wait | 60 s | 100.0% | +0.0 (+0.0..+0.0) | 196 s | 381 s | 173 s | 49.7% | 23.2% |
| 2.00 | batch-travel | 60 s | 100.0% | +0.0 (+0.0..+0.0) | 196 s | 381 s | 173 s | 49.7% | 23.2% |

One demand level, one city size and one patience distribution were tried. The
crossover near 1.5 is a property of this setup, not a general threshold.

## Solve time

`go run ./cmd/scale` times `Solve`, including routing, for the original solver
(`internal/reference`) and the current one, and fails if they disagree on riders
served, total wait or feasible pairs. They agreed on all 311 batches compared.

Milliseconds, as the range over three runs. Machine: a shared 4-core cloud VM, Intel
Xeon 2.10 GHz, Go 1.27.5, with other builds excluded by a lock but the host not
isolated. The spread is large, so read the ratios as rough. The original is too slow
for many samples, so its maximum is shown instead of a p99, with the count.

| Scenario | Nodes | Drivers × riders | Feasible pairs | Before p50 | Before max (n) | After p50 | After p99 (n) | p50 ratio | 1 CPU p50 (ratio) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| nodes-1k | 900 | 200 × 200 | 24,666 | 160–240 | 192–329 (100) | 22–35 | 26–56 (200) | 7–8× | 20 (7×) |
| nodes-10k | 10,000 | 200 × 200 | 3,329 | 969–1,110 | 1,093–1,316 (30) | 38–87 | 61–132 (200) | 13–27× | 84 (12×) |
| nodes-90k | 90,000 | 200 × 200 | 374 | 11,927–14,431 | 12,119–14,465 (2) | 145–204 | 194–290 (100) | 71–86× | - |
| batch-50 | 10,000 | 50 × 50 | 210 | 232–292 | 278–360 (100) | 10–15 | 15–28 (200) | 16–23× | 19 (12×) |
| batch-1000 | 10,000 | 1,000 × 1,000 | 83,522 | 5,941–6,389 | 6,153–7,843 (5) | 222–292 | 274–342 (100) | 22–29× | 498 (12×) |
| scarce | 10,000 | 50 × 1,000 | 4,209 | 2,020–2,311 | 2,249–2,584 (12) | 18–20 | 23–27 (200) | 112–113× | 29 (76×) |
| idle | 10,000 | 1,000 × 50 | 4,153 | 2,276–2,725 | 2,379–2,861 (12) | 10–19 | 14–32 (200) | 143–220× | 21 (144×) |
| loose | 900 | 300 × 300 | 90,000 | 334–514 | 378–684 (50) | 47–64 | 63–99 (200) | 7–8× | 52 (7×) |

Raw: [run 1](benchmarks/scale-run1.jsonl), [run 2](benchmarks/scale-run2.jsonl),
[run 3](benchmarks/scale-run3.jsonl), [`GOMAXPROCS=1`](benchmarks/scale-1cpu.jsonl)
(one run, without the slowest scenario). The original is single-threaded; the last
column removes the current solver's parallel trip routing from the comparison.

Riders wait at most 3 to 8 minutes for pickup, except in `loose`, where the deadline
prunes nothing and the gain is smallest. `scarce` and `idle` gain most, because the
search starts from the scarcer side. The original refused graphs above 20,000 nodes;
its copy has that limit lifted to run `nodes-90k`.

A CPU profile of the original attributed about 97% of a `nodes-10k` solve and 70% of
a `batch-1000` solve to full-graph Dijkstra, and most of the rest to searching the
whole flow network once per match. `loose` was the reverse: three quarters matching.
Repeat it on the current solver with `-cpuprofile`.

Building a 10,000-node snapshot takes 4.9 to 5.7 ms, against 5.5 to 6.1 ms before
([five runs](benchmarks/snapshot.txt), `go test -run '^$' -bench Snapshot -count 5
-benchtime 0.5s ./dispatch`), although it now also indexes reverse arcs and components.

## Static batches

The original experiment. All requests share time zero, greedy serves them in ID
order, and the drivers never move again, so it says nothing about rolling dispatch.

Raw output: [local.jsonl](benchmarks/local.jsonl).

Recorded on 2026-09-04 America/Chicago (2026-09-05 UTC), Apple M2, macOS 26.5.2,
Go 1.27.1. One uncontrolled desktop run per seed, no CPU pinning or statistical
repetitions. Reproduce with `go run ./cmd/experiment`; the
served counts and waits still match, solve times and routing query counts do not
because the solver has changed.

Each seed builds a synthetic 30 × 30 bidirectional road grid with 1,000 ms per
edge, 150 drivers, and 150 requests with pickup deadlines from 3,000 to 15,000 ms.
Both strategies use the same road routes, availability constraints, feasibility
filter, and snapshot. Greedy processes request IDs in order, selecting the nearest
eligible free driver. Batch matching maximizes served requests first, then
minimizes aggregate wait among assignments of that cardinality.

| Seed | Greedy served | Batch served | Greedy wait ms | Batch wait ms | Greedy solve ms | Batch solve ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 7 | 137 | 150 | 351,000 | 438,000 | 21.901 | 33.270 |
| 19 | 140 | 149 | 388,000 | 383,000 | 21.029 | 32.389 |
| 41 | 134 | 150 | 335,000 | 491,000 | 21.088 | 32.191 |

Totals: **449/450 served by batch matching, 411/450 by greedy**. Batch optimization
adds solver time and can increase aggregate wait by serving more requests. Wait
sums are over different served sets; they are not an apples-to-apples latency
comparison. The objective does not guarantee smaller maximum individual wait.
Solve timing includes routing, feasible-pair construction, and assignment, while
graph construction is outside the timed region.

The respective seeds produce 3,683, 3,505, and 3,074 feasible pairs and perform 289,
283, and 288 routing queries. Routing vectors are reused only for the current
source; the implementation does not retain a quadratic all-sources distance table.

This is a grid experiment, not a city map or historical trip replay. It excludes
networking, live driver acceptance, traffic prediction, pooled rides, demand
forecasting, pricing, and transactional assignment. Serving more riders on this
workload does not establish improvement on a production marketplace. The exact
small-instance oracle tests establish the implemented objective independently of
these benchmark outcomes.
