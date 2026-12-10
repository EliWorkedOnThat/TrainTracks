-- Traffic light, per client: up to capacity requests while green,
-- none while red, then repeat. Green starts at the client's first request.
-- KEYS[1] = client key
-- ARGV[1] = capacity, ARGV[2] = green time (µs), ARGV[3] = red time (µs)
-- Replies {allowed (1 or 0), µs until a retry would be allowed}.

local key = KEYS[1]
local capacity = tonumber(ARGV[1])
local green = tonumber(ARGV[2])
local cycle = green + tonumber(ARGV[3])

local t = redis.call("TIME")
local now = tonumber(t[1]) * 1000000 + tonumber(t[2]) -- µs

local state = redis.call("HMGET", key, "start", "count")
local start = tonumber(state[1]) or now
local count = tonumber(state[2]) or 0

-- Cycle over: jump ahead by every whole cycle that passed.
local elapsed = now - start
if elapsed >= cycle then
  start = start + math.floor(elapsed / cycle) * cycle
  count = 0
  elapsed = now - start
end

-- Red, or green but used up: wait for the next green.
if elapsed >= green or count >= capacity then
  return {0, cycle - elapsed}
end

redis.call("HSET", key, "start", start, "count", count + 1)
redis.call("PEXPIRE", key, math.ceil((cycle - elapsed) / 1000)) -- forget it when the cycle ends
return {1, 0}
