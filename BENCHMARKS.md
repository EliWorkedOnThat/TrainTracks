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

Each number is the median of 5 runs, in nanoseconds per `Allow()` call. `parallel` is 12 goroutines sharing one limiter.

| Algorithm | allow | reject | parallel | B/op (allow) |
|---|---|---|---|---|
| FixedWindow | 11.7 | 11.3 | 37.0 | 0 |
| TrafficLight | 12.0 | 11.5 | 36.8 | 0 |
| LeakyBucket | 12.4 | 12.2 | 37.2 | 0 |
| SlidingWindowCounter | 12.7 | 12.1 | 37.7 | 0 |
| TokenBucket | 15.4 | 18.8 | 40.3 | 0 |
| SlidingWindow (log) | 54.9 | 15.9 | 108 | 110 |

No benchmark allocates on the reject path. `allocs/op` is 0 everywhere; see SlidingWindow below for why it can show 0 allocations and still use memory.

## How the benchmarks are built

Each algorithm has one `BenchmarkX` function that passes two configs to the shared `benchLimiter` helper in `limiter_test.go`. The helper runs three sub-benchmarks, the same way for every algorithm. The layout follows other Go rate limiters such as [sethvargo/go-limiter](https://github.com/sethvargo/go-limiter) and [clipperhouse/rate](https://github.com/clipperhouse/rate).

| Sub-benchmark | Setup | Measures |
|---|---|---|
| `allow` | A limit so large it is never reached | The allowed path, one goroutine |
| `reject` | The limiter is used up before timing starts | The rejected path, one goroutine |
| `parallel` | Same as `allow`, run with `b.RunParallel` | Many goroutines sharing one limiter |

Most libraries only measure the allowed path. `reject` is included here because a limiter does most of its work rejecting requests during an attack.

To keep the comparison fair:

- Every algorithm is called through the `Limiter` interface, the same way `PerClient` and the middleware call it.
- Windows and cycles are one hour long, so none resets during a run.
- `benchLimiter` checks that the `allow` limiter still allows after the run and that the `reject` limiter rejects before and after. A config that drifts onto the wrong path fails the benchmark instead of reporting a misleading number.

## Findings

- **Five of the six algorithms cost about the same: 11 to 16 ns.** Most of that goes to `mu.Lock()`/`Unlock()` and `time.Now()`, which every algorithm does first. The algorithm's own math is a small part.
- **No garbage in five of six.** Those `Allow()` calls create nothing for the garbage collector to clean up.
- **TokenBucket is a little slower, and slower still when rejecting.** It does floating-point refill math on every call, and each rejection also sets the cooldown time.
- **SlidingWindow (log) is the expensive one.** It stores a timestamp for every allowed request. The `allow` benchmark uses a 1 ms window, so old timestamps expire while new ones arrive, as in real traffic. Every so often the list needs a bigger backing array and gets copied. That happens rarely enough that `allocs/op` rounds to 0, but it averages 110 bytes and roughly 40 ns extra per call. Its rejections are cheap, because rejected requests are not stored. A fixed-size ring buffer would remove the copying; that is a possible improvement.
- **Sharing one limiter costs about 3x.** With 12 goroutines calling one limiter, each call takes ~37 ns, because the goroutines wait for each other at the lock. SlidingWindow's slower calls hold the lock longer, so it suffers most.
- **For scale:** an HTTP request takes thousands of nanoseconds to handle, so even 100 ns of limiting is a small fraction of it.

## Still to measure

- `PerClient` with 10, 10k and 1M clients. As in the libraries above, generate the keys before timing and cycle through them with `keys[i%len(keys)]`.
- The full middleware
- `ttredis` against a real Redis
