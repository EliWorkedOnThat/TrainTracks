-- Fixed window: up to capacity requests per window, per client.
-- A window starts at the client's first request after the last one ended.
-- KEYS[1] = client key
-- ARGV[1] = capacity, ARGV[2] = window (µs)
-- Replies {allowed (1 or 0), µs until a retry would be allowed}.

local key = KEYS[1]
local capacity = tonumber(ARGV[1])
local window = tonumber(ARGV[2])

local t = redis.call("TIME")
local now = tonumber(t[1]) * 1000000 + tonumber(t[2]) -- µs

local state = redis.call("HMGET", key, "start", "count")
local start, count = tonumber(state[1]), tonumber(state[2])

-- No window yet, or it's over: start a new one now.
if start == nil or now - start >= window then
  start, count = now, 0
end

local wait = start + window - now -- until this window ends
if count >= capacity then
  return {0, wait}
end

redis.call("HSET", key, "start", start, "count", count + 1)
redis.call("PEXPIRE", key, math.ceil(wait / 1000)) -- forget it when the window ends
return {1, 0}
