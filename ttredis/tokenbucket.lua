-- Token bucket with optional cooldown, per client.
-- KEYS[1] = client key
-- ARGV[1] = capacity, ARGV[2] = refill rate (tokens per second),
-- ARGV[3] = cooldown (µs), ARGV[4] = initial tokens
-- Replies {allowed (1 or 0), µs until a retry would be allowed}.

local key = KEYS[1]
local capacity = tonumber(ARGV[1])
local rate = tonumber(ARGV[2]) / 1000000 -- tokens per µs
local cooldown = tonumber(ARGV[3])
local initial = tonumber(ARGV[4])

local t = redis.call("TIME")
local now = tonumber(t[1]) * 1000000 + tonumber(t[2]) -- µs

local state = redis.call("HMGET", key, "tokens", "last", "cooldown_until")
local tokens = tonumber(state[1]) or initial
local last = tonumber(state[2]) or now
local cooldown_until = tonumber(state[3]) or 0

-- Refill tokens earned since last, capped at capacity.
if now > last then
  tokens = math.min(tokens + (now - last) * rate, capacity)
  last = now
end

-- Checked before a new cooldown is set, so rejections don't extend it.
local allowed = 0
if now >= cooldown_until then
  if tokens >= 1 then
    tokens = tokens - 1
    allowed = 1
  else
    cooldown_until = now + cooldown
  end
end

redis.call("HSET", key, "tokens", tokens, "last", last, "cooldown_until", cooldown_until)

-- Forget it once the bucket is full and any cooldown is over.
local full_in = (capacity - tokens) / rate
redis.call("PEXPIRE", key, math.max(math.ceil(math.max(full_in, cooldown_until - now) / 1000), 1))

if allowed == 1 then
  return {1, 0}
end

-- The longer of the cooldown and the time to refill one token (+1µs margin).
local refill_wait = 0
if tokens < 1 then
  refill_wait = math.ceil((1 - tokens) / rate) + 1
end
return {0, math.max(cooldown_until - now, refill_wait)}
