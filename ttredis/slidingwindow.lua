-- Sliding window log, per client: a list of allowed request times.
-- KEYS[1] = client key
-- ARGV[1] = capacity, ARGV[2] = window (µs)
-- Replies {allowed (1 or 0), µs until a retry would be allowed}.

local key = KEYS[1]
local capacity = tonumber(ARGV[1])
local window = tonumber(ARGV[2])

local t = redis.call("TIME")
local now = tonumber(t[1]) * 1000000 + tonumber(t[2]) -- µs
local cutoff = now - window -- times at or before cutoff no longer count

-- Drop expired times; they're oldest first, so stop at the first live one.
while true do
  local oldest = tonumber(redis.call("LINDEX", key, 0))
  if oldest == nil or oldest > cutoff then
    break
  end
  redis.call("LPOP", key)
end

-- Full: wait until the oldest time expires.
if redis.call("LLEN", key) >= capacity then
  local oldest = tonumber(redis.call("LINDEX", key, 0))
  return {0, oldest + window - now}
end

redis.call("RPUSH", key, now)
redis.call("PEXPIRE", key, math.ceil(window / 1000)) -- forget it when the newest expires
return {1, 0}
