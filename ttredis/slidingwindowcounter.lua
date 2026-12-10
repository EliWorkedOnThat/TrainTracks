-- Sliding window counter, per client.
-- KEYS[1] = client key
-- ARGV[1] = capacity, ARGV[2] = window (µs)
-- Replies {allowed (1 or 0), µs until a retry would be allowed}.

local key = KEYS[1]
local capacity = tonumber(ARGV[1])
local window = tonumber(ARGV[2])

local t = redis.call("TIME")
local now = tonumber(t[1]) * 1000000 + tonumber(t[2]) -- µs

local state = redis.call("HMGET", key, "start", "cur", "last")
local start = tonumber(state[1]) or now
local cur = tonumber(state[2]) or 0
local last = tonumber(state[3]) or 0

-- Window over: roll the counts forward.
local elapsed = now - start
if elapsed >= window then
  if elapsed >= 2 * window then
    last = 0 -- 2+ windows passed: previous window was empty
  else
    last = cur -- current becomes previous
  end
  cur = 0
  start = start + math.floor(elapsed / window) * window
  elapsed = now - start
end

-- Share of the previous window still inside the sliding window.
local estimate = last * (1 - elapsed / window) + cur

if estimate >= capacity then
  -- Current window full: the next window starts with cur as its fading
  -- previous count, so 1µs into it is enough.
  if cur >= capacity then
    return {0, window - elapsed + 1}
  end
  -- Solve for the moment t the previous count fits: last*(1 - t/window) < capacity - cur.
  local fits_at = window * (1 - (capacity - cur) / last)
  return {0, math.ceil(fits_at - elapsed) + 1}
end

redis.call("HSET", key, "start", start, "cur", cur + 1, "last", last)
redis.call("PEXPIRE", key, math.ceil((start + 2 * window - now) / 1000)) -- forget it once both counts are 0
return {1, 0}
