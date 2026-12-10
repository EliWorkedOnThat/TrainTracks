-- Fixed window: up to capacity requests per window, per key.
-- KEYS[1] = the client's key
-- ARGV[1] = capacity, ARGV[2] = window length in ms
-- Returns {allowed (1 or 0), ms until a retry would be allowed}

local count = redis.call("INCR", KEYS[1])
if count == 1 then
  redis.call("PEXPIRE", KEYS[1], ARGV[2]) -- first request starts the window
end

if count > tonumber(ARGV[1]) then
  return {0, redis.call("PTTL", KEYS[1])}
end
return {1, 0}
