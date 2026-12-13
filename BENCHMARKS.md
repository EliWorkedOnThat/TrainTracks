# Benchmarks

How fast TrainTracks is, measured with Go's built-in benchmarks: the six algorithms, `PerClient`, the HTTP middleware, and the Redis limiters in `ttredis`. The benchmarks live in each file's `_test.go` under `// Benchmarks`.

## Running them

```
go test -bench . -benchmem -run '^$' -count 5
```

- `-bench .` runs every benchmark. Use a name instead of `.` to pick some, e.g. `-bench FixedWindow`.
- `-benchmem` adds memory columns (`B/op`, `allocs/op`).
- `-run '^$'` skips the normal tests.
- `-count 5` runs each benchmark 5 times, to show how much the numbers vary.

The Redis benchmarks skip themselves unless `TTREDIS_REDIS_ADDR` points at a real Redis:

```
docker run -d --name ttredis-bench -p 6379:6379 redis:7-alpine
TTREDIS_REDIS_ADDR=localhost:6379 go test ./ttredis -bench . -benchmem -run '^$' -count 5
```

## Machine

| | |
|---|---|
| CPU | AMD Ryzen 5 5600 (6 cores, 12 threads) |
| OS | Windows 11, amd64 |
| Go | 1.26.2 |
| Redis | 7.4.12 in Docker Desktop (WSL 2), same machine |
| Date | 2026-12-11 (algorithms), 2026-12-12 (the rest) |

Numbers depend on the machine. Compare them only with results from the same machine.

## Results

### Algorithms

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

### PerClient

Nanoseconds per `Allow(key)` call, median of 5 runs. Each client has a FixedWindow that never fills up. The keys are created before timing, and the benchmark cycles through them.

| Benchmark | ns/op | B/op |
|---|---|---|
| `clients=1` | 34.8 | 0 |
| `clients=10` | 34.7 | 0 |
| `clients=10000` | 51.9 | 0 |
| `clients=1000000` | 168 | 0 |
| `parallel` (12 goroutines, 10,000 clients) | 12.9 | 0 |

Before sharding (one lock for all clients), `parallel` was 126 ns and `clients=1` was 28.4 ns.

### Middleware

Nanoseconds per request through `Middleware` with `PerClient`, `ByIP` and an empty handler, median of 5 runs. The response writer throws the output away, so only the middleware is measured, not the network or `net/http`.

| Benchmark | ns/op | B/op | allocs/op |
|---|---|---|---|
| `allow` (200) | 60.6 | 0 | 0 |
| `reject` (429 with Retry-After) | 399 | 68 | 5 |

### ttredis

Microseconds per `Decide` call against a real Redis, median of 5 runs. `ping` is a Redis `PING`: the round trip with no script.

| Algorithm | allow | reject | parallel |
|---|---|---|---|
| *ping* | *394* | | |
| FixedWindow | 424 | 405 | 67.6 |
| TokenBucket | 445 | 437 | 70.6 |
| LeakyBucket | 460 | 431 | 75.2 |
| SlidingWindow (log) | 451 | 444 | 79.6 |
| SlidingWindowCounter | 436 | 430 | 70.9 |
| TrafficLight | 438 | 421 | 83.3 |

Every call allocates about 500 bytes in 12 to 13 allocations, nearly all of it in the go-redis client.

**These numbers are mostly the network, and this network is slow.** Docker Desktop on Windows runs Redis in a virtual machine, so even `localhost` goes through a virtual network. Expect lower numbers when Redis runs natively or on a fast LAN. Measure on your own setup before planning around them.

## How the benchmarks are built

### Algorithms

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

### PerClient, middleware and ttredis

- **PerClient** can't use `benchLimiter`: its `Allow(key string)` takes a key, so it isn't a `Limiter`. `BenchmarkPerClient` wraps a FixedWindow, since the wrapper costs the same whichever algorithm is inside. `clients=1` is the wrapper's own cost; the larger sizes show what a big map adds. Afterwards it checks that the map holds exactly `n` clients.
- **Middleware** reuses one request and a `discardWriter`, a ResponseWriter that keeps nothing. `httptest.ResponseRecorder` would keep every response body and grow by megabytes during a run. The benchmark checks the status code (200 or 429) after the run.
- **ttredis** uses the same `allow`, `reject` and `parallel` layout as the algorithms, through the `benchRedis` helper in `ttredis/realredis_test.go`. Each run uses fresh key names, so old keys in Redis don't interfere. Capacities are `1 << 30` rather than `math.MaxInt`, because Lua stores numbers as floats.

## Findings

- **Five of the six algorithms cost about the same: 11 to 16 ns.** Most of that goes to `mu.Lock()`/`Unlock()` and `time.Now()`, which every algorithm does first. The algorithm's own math is a small part.
- **No garbage in five of six.** Those `Allow()` calls create nothing for the garbage collector to clean up.
- **TokenBucket is a little slower, and slower still when rejecting.** It does floating-point refill math on every call, and each rejection also sets the cooldown time.
- **SlidingWindow (log) is the expensive one.** It stores a timestamp for every allowed request. The `allow` benchmark uses a 1 ms window, so old timestamps expire while new ones arrive, as in real traffic. Every so often the list needs a bigger backing array and gets copied. That happens rarely enough that `allocs/op` rounds to 0, but it averages 110 bytes and roughly 40 ns extra per call. Its rejections are cheap, because rejected requests are not stored. A fixed-size ring buffer would remove the copying; that is a possible improvement.
- **Sharing one limiter costs about 3x.** With 12 goroutines calling one limiter, each call takes ~37 ns, because the goroutines wait for each other at the lock. SlidingWindow's slower calls hold the lock longer, so it suffers most.
- **For scale:** an HTTP request takes thousands of nanoseconds to handle, so even 100 ns of limiting is a small fraction of it.
- **PerClient adds about 23 ns per call** on top of the limiter: hashing the key to pick a shard, the shard's lock, `time.Now()` and one map lookup (`clients=1`).
- **A big map is slower even though the code is the same.** With 1 million clients each call takes ~168 ns, about 5x `clients=1`. The map and the limiters no longer fit in the CPU cache, so most calls wait on main memory.
- **Sharding makes PerClient scale.** Clients are split into 64 shards, each with its own lock, and a key's hash picks its shard. Under `parallel`, 12 goroutines now mostly use different locks, so each call takes ~13 ns instead of ~126 ns with one shared lock (about 10x). The cost is ~6 ns more per call with one goroutine, for hashing the key. The hash uses a random seed, so nobody can pick keys that all land in one shard.
- **The middleware adds about 26 ns** to an allowed request (key from `ByIP`, `Decide`), and allocates nothing. Measured the same day, the middleware with the old single-lock `PerClient` took ~48 ns, so sharding costs an allowed request ~12 ns with one goroutine and pays off when requests arrive at the same time.
- **A 429 costs about 7x an allowed request** (~399 ns, 5 allocations): the `Retry-After` value, the headers `http.Error` sets, and its formatted body. A custom `OnLimited` that writes less is cheaper.
- **With Redis, the round trip is almost the whole cost.** A `Decide` takes about as long as a `PING`, and all six algorithms land within the run-to-run noise of each other. The algorithm choice barely matters for speed here; pick it for its behavior.
- **Redis handles concurrent callers well.** 12 goroutines get ~6x the throughput of one (~70 µs per call instead of ~430 µs), because go-redis keeps a pool of connections and each request mostly waits on the network, not on the others. One process on this machine reached about 14,000 decisions per second.

## Ideas for later

- Memory per client for each algorithm, to size `PerClient` for a given number of clients.
- ttredis with Redis running natively on Linux, to show the cost without Docker Desktop's virtual network.
