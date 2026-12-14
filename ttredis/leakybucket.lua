-- Leaky bucket (as a meter), per client.
-- KEYS[1] = client key
-- ARGV[1] = capacity, ARGV[2] = leak rate (per second)
-- Replies {allowed (1 or 0), µs until a retry would be allowed}.

local key = KEYS[1]
local capacity = tonumber(ARGV[1])
local rate = tonumber(ARGV[2]) / 1000000 -- drained per µs

-- Longest wait or TTL, in µs: 2^53 (~285 years) is exact as a float and fits
-- a Go Duration. Tiny rates would otherwise give waits Redis can't take.
local MAX_US = 9007199254740992

-- µs until amount more water drains, at most MAX_US. A rate that rounded
-- to 0 gives inf here, which is clamped too.
local function wait_for(amount)
  if amount <= 0 then
    return 0
  end
  return math.min(amount / rate, MAX_US)
end

local t = redis.call("TIME")
local now = tonumber(t[1]) * 1000000 + tonumber(t[2]) -- µs

local state = redis.call("HMGET", key, "level", "last")
local level = tonumber(state[1]) or 0
local last = tonumber(state[2]) or now

-- Drain what leaked since last, never below 0.
if now > last then
  level = math.max(level - (now - last) * rate, 0)
  last = now
end

-- One more unit would overflow: wait for the excess to drain (+1µs margin).
if level + 1 > capacity then
  return {0, math.ceil(wait_for(level + 1 - capacity)) + 1}
end

level = level + 1
redis.call("HSET", key, "level", level, "last", last)
redis.call("PEXPIRE", key, math.max(math.ceil(wait_for(level) / 1000), 1)) -- forget it once empty
return {1, 0}
