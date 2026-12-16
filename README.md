# TrainTracks

[![Tests](https://github.com/EliWorkedOnThat/TrainTracks/actions/workflows/test.yml/badge.svg)](https://github.com/EliWorkedOnThat/TrainTracks/actions/workflows/test.yml)

Rate limiting for Go: six algorithms behind one small interface, ready-made presets, per-client limits, and HTTP middleware.

> **Status:** pre-v1 (v0.x). It is tested and usable, but the API may still change before v1.0.0. Minor versions (v0.6 → v0.7) may break code; patch versions won't.

```go
limiter, _ := traintracks.NewFixedWindow(traintracks.FixedWindowConfig{
	Timeframe: time.Minute,
	Capacity:  100,
})

if !limiter.Allow() {
	// too many requests
}
```

## Install

```sh
go get github.com/EliWorkedOnThat/TrainTracks
```

Requires Go 1.26 or later.

## Algorithms

Every limiter has one method, `Allow() bool`, and satisfies the `Limiter` interface. They are all safe for concurrent use.

| Algorithm | Constructor | Memory | Behavior |
|---|---|---|---|
| Token bucket | `NewTokenBucket` | Constant | Allows bursts up to `Capacity`, then a steady `RefillRate` per second. Optional cooldown. |
| Fixed window | `NewFixedWindow` | Constant | Counts requests per window. Simplest, but a client can get up to 2× `Capacity` across a window boundary. |
| Sliding window log | `NewSlidingWindow` | One timestamp per allowed request (up to `Capacity`) | Exact: never more than `Capacity` in any `Window`. |
| Leaky bucket | `NewLeakyBucket` | Constant | Each request adds one unit to a bucket that drains at `LeakRate` per second. Rejects when it would overflow `Capacity`. |
| Sliding window counter | `NewSlidingWindowCounter` | Constant | Close approximation of the sliding log, using two counters. Assumes the previous window's requests were evenly spread. |
| Traffic light | `NewTrafficLight` | Constant | Repeats a cycle: up to `Capacity` requests during `GreenTime`, then none during `RedTime`. |

**Which one?** Start with the **sliding window counter**: it's smooth and cheap. Use the **token bucket** or **leaky bucket** if you want to allow short bursts at a steady long-run rate, the **sliding window log** if you need an exact limit and `Capacity` is small, the **fixed window** if you want the simplest behavior to reason about, and the **traffic light** if you want requests to pause completely on a schedule.

### Token bucket

```go
tb, err := traintracks.NewTokenBucket(traintracks.TokenBucketConfig{
	Capacity:          10,              // largest burst
	RefillRate:        2,               // tokens added per second
	InitialTokenCount: 10,              // start full (0 = start empty)
	CooldownDuration:  5 * time.Second, // optional: lockout after running out
})
```

- `InitialTokenCount` defaults to 0, so the bucket **starts empty** unless you set it.
- With `CooldownDuration` set, running out of tokens rejects every request until the cooldown ends. Tokens keep refilling during it. `0` turns cooldowns off.
- `tb.CooldownRemaining()` returns the time left in the cooldown. `tb.InCooldown()` reports whether one is active. For the full wait (cooldown or refill, whichever is longer), use `tb.RetryAfter()`.

### Leaky bucket

```go
lb, err := traintracks.NewLeakyBucket(traintracks.LeakyBucketConfig{
	Capacity: 10, // bucket size (largest burst)
	LeakRate: 2,  // units drained per second (long-run rate)
})
```

- The bucket **starts empty**, so a new client can make `Capacity` requests at once before the limit kicks in.
- This is the "meter" version: a request that would overflow is rejected right away, not queued.
- It behaves like a token bucket that starts full with no cooldown. Pick whichever model is easier for you to think about.

### Fixed window

```go
fw, err := traintracks.NewFixedWindow(traintracks.FixedWindowConfig{
	Timeframe: time.Minute, // length of each window
	Capacity:  100,         // max requests per window
})
```

Windows start when the limiter is created and stay aligned to that time.

### Sliding window log

```go
sw, err := traintracks.NewSlidingWindow(traintracks.SlidingWindowConfig{
	Window:   time.Minute, // measured back from now
	Capacity: 100,         // max requests in any window
})
```

### Sliding window counter

```go
swc, err := traintracks.NewSlidingWindowCounter(traintracks.SlidingWindowCounterConfig{
	Window:   time.Minute,
	Capacity: 100,
})
```

### Traffic light

```go
tl, err := traintracks.NewTrafficLight(traintracks.TrafficLightConfig{
	Capacity:  100,              // max requests per green phase
	GreenTime: 50 * time.Second, // requests allowed
	RedTime:   10 * time.Second, // all requests rejected
})
```

- The light **starts green** when it's created, and the cycle stays on that schedule even when no requests arrive.
- **One shared light:** every client sees the same green and red, so when it turns green, everyone who was waiting arrives at once.
- **Inside `PerClient`:** each client gets its own light, and its cycle starts at that client's first request. Set `IdleTimeout` to at least `GreenTime + RedTime`.

## Presets

Don't want to pick numbers yourself? Every algorithm has a preset function that returns a ready-made config for one of three levels: `Strict`, `Medium`, or `Light`.

```go
limiter, err := traintracks.NewSlidingWindowCounter(
	traintracks.SlidingWindowCounterPreset(traintracks.Medium),
)
```

A preset returns a config, not a limiter, so you can change a field before using it:

```go
cfg := traintracks.TokenBucketPreset(traintracks.Strict)
cfg.CooldownDuration = time.Minute
tb, err := traintracks.NewTokenBucket(cfg)
```

Each level allows about the same long-run rate whichever algorithm you use, so switching algorithms changes *how* requests are counted, not *how strict* the limit is:

| | `Strict` | `Medium` | `Light` |
|---|---|---|---|
| Long-run rate | 10/min | 60/min | 300/min |
| `FixedWindowPreset`, `SlidingWindowPreset`, `SlidingWindowCounterPreset` | 10 per minute | 60 per minute | 300 per minute |
| `TokenBucketPreset` | Burst 5, refill 1 every 6s, starts full, 30s cooldown | Burst 20, refill 1/s, starts full | Burst 50, refill 5/s, starts full |
| `LeakyBucketPreset` | Burst 5, drains 1 every 6s | Burst 20, drains 1/s | Burst 50, drains 5/s |
| `TrafficLightPreset` | 10 per cycle, 30s green / 30s red | 60 per cycle, 50s green / 10s red | 300 per cycle, 55s green / 5s red |

- The token and leaky buckets allow their burst on top of the rate, so a new client can get a little more in its first minute (for example 15 instead of 10 on `Strict`).
- The `Strict` token bucket's cooldown only starts when a client asks again after running out, so clients that respect the limit never see it.
- **With `PerClient`:** every preset forgets a client's history within 1 minute, so an `IdleTimeout` of 1 minute or more is safe.
- The sliding window log stores one timestamp per request, so `SlidingWindowPreset(Light)` uses a few KB per client. With many clients, prefer the sliding window counter.
- An unknown preset, such as `Preset(0)`, returns an empty config, which the constructor rejects with an error.

## Per-client limits

Each algorithm limits a single stream of requests. To give every client its own limit, wrap one in `PerClient`:

```go
pc, err := traintracks.NewPerClient(traintracks.PerClientConfig{
	IdleTimeout: time.Hour, // forget clients idle this long (0 = never)
	MaxClients:  100_000,   // about the most clients kept at once (0 = no limit)
	NewLimiter: func() traintracks.Limiter {
		l, _ := traintracks.NewSlidingWindowCounter(traintracks.SlidingWindowCounterConfig{
			Window:   time.Minute,
			Capacity: 60,
		})
		return l
	},
})

pc.Allow("user_42") // user_42's limit
pc.Allow("user_99") // a separate limit for user_99
```

`NewLimiter` is called the first time each key is seen. A key can be anything: an IP, a user ID, an API key.

`IdleTimeout` removes clients that haven't made a request in that long, so memory doesn't grow forever. Cleanup runs during `Allow` at most once per `IdleTimeout`, so there's no background goroutine to stop. Clients are split into 64 shards that clean up separately, each when one of its own clients makes a request. A client may stay in memory for up to twice `IdleTimeout`, or longer if no other client in its shard makes a request.

> **Set `IdleTimeout` at least as long as your limiter remembers**: the window length, the time to refill (or drain) the bucket fully, a full green + red cycle, or the cooldown, whichever is longest. A removed client starts again with a fresh limiter. If the timeout is shorter, a client can use up its limit, wait out the timeout, and get a full limit back early.

`MaxClients` caps how many clients are kept in memory, so a flood of new keys (for example, an attacker making up IPs or API keys) can't use up your server's memory. Once it's reached, **new clients are rejected** until idle clients are cleaned up. Clients already known keep working normally. Nobody is pushed out to make room, because a pushed-out client would come back with a fresh, full limit. Each of the 64 shards holds its share of `MaxClients`, rounded up, so the real limit can be a little higher, and one shard can fill up before the total is reached. A rejected new client gets no `Retry-After`, since it has no limiter yet. Set `IdleTimeout` along with `MaxClients`, or a full shard stays full.

> **Check your config.** `NewLimiter` can't return an error, so the example above ignores it. If the config were invalid, `l` would be nil and `Allow` would panic. Since the config is the same every time, create one limiter with it at startup and check the error there.

## HTTP middleware

`Middleware` applies a limiter to every request: a `PerClient`, or a limiter from [`ttredis`](#redis-one-limit-across-many-servers). A `KeyFunc` decides who each request belongs to:

```go
mux := http.NewServeMux()
mux.HandleFunc("/", hello)

limit, err := traintracks.Middleware(traintracks.MiddlewareConfig{
    Limiter:   pc,
    Key:       traintracks.ByIP,
})
if err != nil {
    log.Fatal(err)
}
http.ListenAndServe(":8080", limit(mux))
```

`Middleware` returns an error if `Limiter` or `Key` is missing (`ErrNilLimiter`, `ErrNilKey`).

To limit by client ID instead of IP, change the key:

```go
Key: traintracks.ByHeader("X-API-Key"),
```

| Key function | Keys requests by |
|---|---|
| `ByIP` | The caller's IP address, from `r.RemoteAddr` (`ip:port` or a bare IP). IPv6 callers are keyed by their /64 (e.g. `2001:db8:1:2::/64`), since one customer can use any address in it. Anything that isn't an IP gives no key |
| `ByHeader(name)` | The value of the named header, hashed to a 20-character key so long values can't use up memory |

Any function with the signature `func(*http.Request) (string, bool)` is a `KeyFunc`, so you can write your own. For example, you could read the user ID your auth middleware stored in the request context. Return `false` when there's no key.

Responses:

- **429 Too Many Requests**: the client is over its limit. A `Retry-After` header says how many seconds to wait, rounded up.
- **400 Bad Request**: the `KeyFunc` found no key, for example a missing header. Requests without a key are rejected rather than let through, so leaving out a header can't be used to skip the limit.

### Custom responses

To send your own response instead, set `OnLimited` and `OnMissingKey`. Leave either one out to keep the default.

```go
limit, err := traintracks.Middleware(traintracks.MiddlewareConfig{
    Limiter:   pc,
    Key:       traintracks.ByHeader("X-API-Key"),
    OnLimited: func(w http.ResponseWriter, r *http.Request, wait time.Duration) {
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(http.StatusTooManyRequests)
        fmt.Fprintf(w, `{"error":"slow down","retry_in":%d}`, int(math.Ceil(wait.Seconds())))
    },
    OnMissingKey: func(w http.ResponseWriter, r *http.Request) {
        http.Error(w, "API key required", http.StatusUnauthorized)
    },
})
```

`wait` is how long until the client may retry (`0` if unknown, for example when a `PerClient`'s limiters don't implement `RetryAfterer`). The `Retry-After` header is already set when your function runs.

> **Write the status code yourself.** Your function must call `w.WriteHeader` (or `http.Error`). If it only writes a body, Go sends `200 OK`, and the client won't know it was limited.

### If the limiter fails

A `ttredis` limiter returns an error when Redis is down or too slow. By default `Middleware` then lets the request through ("fails open"), so a Redis outage doesn't take your app down with it. A `PerClient` never fails.

To choose for yourself, set `OnError`. Return `true` to let the request through, or write a response and return `false` to stop it:

```go
OnError: func(w http.ResponseWriter, r *http.Request, err error) bool {
    log.Println("rate limiter:", err)
    http.Error(w, "try again later", http.StatusServiceUnavailable)
    return false
},
```

#### Logging outages

While Redis is down, every request fails, so logging in `OnError` writes one line per request. `LogFailures` wraps a limiter to log once per outage instead: one line when it starts failing, and one when it works again.

```go
limiter, err := ttredis.NewFixedWindow(client, "api", config)
// ...
limit, err := traintracks.Middleware(traintracks.MiddlewareConfig{
    Limiter: traintracks.LogFailures(limiter, nil), // nil: use slog.Default()
    Key:     traintracks.ByIP,
})
```

Pass your own `*slog.Logger` to log somewhere else. Errors still reach `OnError` unchanged, so the two work together. Canceled requests (the client hung up) aren't counted as failures.

`Middleware` returns the standard `func(http.Handler) http.Handler` shape, so it works with routers that accept middleware, such as chi's `r.Use`.

> **Behind a proxy or load balancer?** `ByIP` sees the proxy's IP, so every client shares one limit. `ByIP` deliberately ignores `X-Forwarded-For`, because clients can set that header to anything.

## Retry-After

Every limiter has a `RetryAfter()` method. It returns how long until a request would be allowed, or `0` if one would be allowed now. It only looks: it never uses up a request.

```go
if !fw.Allow() {
    fmt.Println("try again in", fw.RetryAfter())
}
```

`PerClient` has the same thing per client: `pc.RetryAfter(key)`. `Middleware` sets the `Retry-After` header on 429 responses from the wait the limiter reports.

Your own `Limiter` can opt in by adding a `RetryAfter() time.Duration` method (the `RetryAfterer` interface). Without one, 429s are sent without the header.

A wait too long for a `time.Duration` (about 292 years, for example from a very small refill rate) is capped at the longest `Duration` instead of overflowing.

## Redis: one limit across many servers

The limiters above keep their counts in memory, so each copy of your app counts on its own: with 3 servers behind a load balancer, a client gets 3 times the limit. Package `ttredis` keeps the counts in Redis instead, so every server shares one limit per client.

```go
import (
    traintracks "github.com/EliWorkedOnThat/TrainTracks"
    "github.com/EliWorkedOnThat/TrainTracks/ttredis"
    "github.com/redis/go-redis/v9"
)

client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})

limiter, err := ttredis.NewFixedWindow(client, "api", traintracks.FixedWindowConfig{
    Timeframe: time.Minute,
    Capacity:  100,
})
if err != nil {
    log.Fatal(err)
}

d, err := limiter.Decide(ctx, "ip:203.0.113.7")
if err != nil {
    // Redis is down or too slow: decide whether to let the request through.
    // (Middleware does this for you; see "If the limiter fails".)
}
if !d.Allowed {
    fmt.Println("try again in", d.RetryAfter)
}
```

All six algorithms are there (`NewTokenBucket`, `NewLeakyBucket`, `NewSlidingWindow`, `NewSlidingWindowCounter`, `NewTrafficLight`), and they take the same configs as the in-memory ones. Presets work too: `ttredis.NewFixedWindow(client, "api", traintracks.FixedWindowPreset(traintracks.Medium))`.

How it differs from the in-memory limiters:

- **One limiter handles every client.** Pass the client's key to `Decide`; there's no `PerClient` to set up.
- **`Decide` returns an error,** because Redis can be down or slow. Use `ctx` to set how long to wait for it.
- **The name keeps limiters apart.** Keys are stored as `traintracks:<name>:<key>`, so two limiters with different names never share counts. Give each limiter its own name, and don't reuse a name for a different algorithm. Names can't contain `:`, because then `"api"` with the key `"login:x"` and `"api:login"` with the key `"x"` would share one Redis key. Use `-` or `.` instead (`"api-login"`).
- **Redis forgets idle clients on its own.** Each key expires once its state no longer matters, so there's no `IdleTimeout` to set.
- **Windows start at each client's first request,** not when the limiter is created. For the token bucket, a client idle long enough to refill completely starts again with `InitialTokenCount`.
- **The sliding window log stores one entry per allowed request,** so large capacities use more Redis memory than the other algorithms.
- **Times are counted in microseconds,** using Redis's clock, so a wait is never more precise than 1µs. Waits are capped at about 285 years (2^53 µs, the largest whole number Lua's floats hold exactly).

Each algorithm runs as a small Lua script inside Redis, so a decision is one round trip and can't be split by another server's request. Requires Redis 5 or newer. Works with `*redis.Client`, `*redis.ClusterClient` and `*redis.Ring`.

## Errors

Constructors check their config and return every problem at once, joined into one error. Check for a specific problem with `errors.Is`:

```go
_, err := traintracks.NewFixedWindow(traintracks.FixedWindowConfig{})
if errors.Is(err, traintracks.ErrInvalidCapacity) {
	// ...
}
```

| Error | Cause |
|---|---|
| `ErrInvalidCapacity` | `Capacity` is less than 1 (or NaN/Inf for the token and leaky buckets) |
| `ErrInvalidTimeframe` | `Timeframe` or `Window` is 0 or less |
| `ErrInvalidRefillRate` | `RefillRate` is 0 or less, NaN, or Inf |
| `ErrInvalidLeakRate` | `LeakRate` is 0 or less, NaN, or Inf |
| `ErrInvalidGreenTime` | `GreenTime` is 0 or less |
| `ErrInvalidRedTime` | `RedTime` is 0 or less |
| `ErrInvalidCycle` | `GreenTime` + `RedTime` is longer than a `time.Duration` can hold (about 292 years) |
| `ErrInvalidCooldown` | `CooldownDuration` is negative |
| `ErrInvalidInitialTokenCount` | `InitialTokenCount` is below 0 or above `Capacity` |
| `ErrNilNewLimiter` | `PerClientConfig.NewLimiter` is nil |
| `ErrInvalidIdleTimeout` | `PerClientConfig.IdleTimeout` is negative |
| `ErrInvalidMaxClients` | `PerClientConfig.MaxClients` is negative |
| `ErrNilLimiter` | `MiddlewareConfig.Limiter` is nil |
| `ErrNilKey` | `MiddlewareConfig.Key` is nil |
| `ttredis.ErrNilClient` | The Redis client passed to a `ttredis` constructor is nil |
| `ttredis.ErrEmptyName` | The name passed to a `ttredis` constructor is empty |
| `ttredis.ErrColonInName` | The name passed to a `ttredis` constructor contains `:` |

## Performance

A call to `Allow()` takes 11–19 ns for every algorithm except the sliding window log, and allocates no memory. When 12 goroutines share one limiter, each call takes about 37 ns, because they take turns at its lock.

| Algorithm | allow | reject | parallel |
|---|---|---|---|
| FixedWindow | 11.7 ns | 11.3 ns | 37.0 ns |
| TrafficLight | 12.0 ns | 11.5 ns | 36.8 ns |
| LeakyBucket | 12.4 ns | 12.2 ns | 37.2 ns |
| SlidingWindowCounter | 12.7 ns | 12.1 ns | 37.7 ns |
| TokenBucket | 15.4 ns | 18.8 ns | 40.3 ns |
| SlidingWindow (log) | 54.9 ns | 15.9 ns | 108 ns |

Measured on an AMD Ryzen 5 5600 with Go 1.26.2. `allow` and `reject` use one goroutine; `parallel` uses 12 sharing one limiter. SlidingWindow is slower because it stores a timestamp for every allowed request. If you want a sliding window at the speed of the others, use SlidingWindowCounter, which estimates the count instead of storing each request.

### PerClient and middleware

| | per call |
|---|---|
| `PerClient`, 1 client | 35 ns |
| `PerClient`, 1,000,000 clients | 168 ns |
| `PerClient`, 12 goroutines at once | 13 ns |
| `Middleware`, allowed request | 61 ns |
| `Middleware`, rejected request (429) | 399 ns |

`PerClient` adds about 23 ns to the limiter, and the middleware about 26 ns more. Neither allocates memory on an allowed request. With a million clients, calls slow down because the clients no longer fit in the CPU cache. `PerClient` splits its clients into 64 shards with a lock each, so goroutines serving different clients rarely wait for each other: with 12 at once, a call takes 13 ns.

### Redis

With `ttredis`, every `Decide` is a round trip to Redis, and that round trip is almost the whole cost. On the machine above, with Redis in Docker Desktop, a call took about 0.4 ms for every algorithm, about the same as a Redis `PING`. With 12 goroutines calling at once, one process made about 14,000 decisions per second. Your numbers depend mostly on the network between your servers and Redis, so measure your own setup.

For how these were measured and how to run them yourself, see [BENCHMARKS.md](https://github.com/EliWorkedOnThat/TrainTracks/blob/master/BENCHMARKS.md).

## Known limitations

- **`PerClient` keeps every client by default.** With `IdleTimeout` and `MaxClients` at 0, each new key adds a limiter that stays in memory, and there is no upper limit. Set both for long-running servers.

## License

MIT. See [LICENSE](LICENSE).
