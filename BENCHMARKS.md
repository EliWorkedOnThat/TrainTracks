# Benchmarks

How fast TrainTracks is, measured with Go's built-in benchmarks. The benchmarks live in each algorithm's `_test.go` file under `// Benchmarks`.

## Running them

```
go test -bench . -benchmem -run '^$' -count 5
```

- `-bench .` runs every benchmark. Use a name instead of `.` to pick some, e.g. `-bench FixedWindow`.
- `-benchmem` adds memory columns (`B/op`, `allocs/op`).
- `-run '^$'` skips the normal tests.
- `-count 5` runs each benchmark 5 times, to show how much the numbers vary.

## Machine

| | |
|---|---|
| CPU | AMD Ryzen 5 5600 (6 cores, 12 threads) |
| OS | Windows 11, amd64 |
| Go | 1.26.2 |
| Date | 2026-12-11 |

Numbers depend on the machine. Compare them only with results from the same machine.

## Results

Each number is the median of 5 runs. All runs are single-goroutine, so the lock is never contended.

| Benchmark | What it measures | ns/op | B/op | allocs/op |
|---|---|---|---|---|
| `FixedWindowAllow` | `Allow()` when there is room (Capacity `math.MaxInt`) | 11.3 | 0 | 0 |
| `FixedWindowReject` | `Allow()` when the window is full (Capacity 1) | 11.2 | 0 | 0 |

## Findings

- **No allocations.** `Allow()` creates no garbage, so it adds no garbage-collector work under heavy traffic.
- **Allowed and rejected calls cost the same.** Most of the ~11 ns goes to `mu.Lock()`/`Unlock()` and `time.Now()`, which both paths do first. The counter check after that is almost free.
- **For scale:** an HTTP request takes thousands of nanoseconds to handle, so ~11 ns of limiting is a tiny fraction of it.

## Still to measure

- The other five algorithms
- Many goroutines at once (`b.RunParallel`)
- `PerClient` with 10, 10k and 1M clients
- The full middleware
- `ttredis` against a real Redis
