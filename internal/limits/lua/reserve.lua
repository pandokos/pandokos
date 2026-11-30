-- reserve.lua: sprint 8.1, section 5.4.
--
-- The semantics of Memory.Reserve, line by line: every limit examined in order, then all counters written atomically or nothing. Concurrency limits (g) are sorted sets of reservation entries with their expiry; rate limits (w) are windows of 61 buckets of one second, on the server's clock.
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: exp, m, record, one key per limit, in request order
-- ARGV:
--   ARGV[1] clock override in ms, empty in production (TIME is read)
--   ARGV[2] the reservation's entry in exp and in the concurrency sets: <tenant>/<reservation ID>
--   ARGV[3] request ID
--   ARGV[4] lifetime in ms
--   ARGV[5] start of the request, Unix s (the instance's clock)
--   ARGV[6] digest of the limits
--   ARGV[7] estimated tokens
--   ARGV[8] number of limits
--   ARGV[9...] per limit, six values: kind (g concurrency, w window, p period), maximum (a cost: millionths), amount (a cost: micro), rem (a cost: the rest in 10^-18, else 0), period start, period end (Unix s; 0 for a rate limit)
-- Answers (an array whose first element is the status):
--   [0, at_ms, expires_ms, counted...]  taken
--   [1, at_ms, first, remaining, retry_ms, reset_ms, over, n, index...]  refused
--   [2, n, index...]  a period counter is not loaded
--   [5]  the request starts before the cut
-- A violated contract is an error reply PKERR <word>.

local MAXINT = 9007199254740991
local BUCKETS = 61
local WINDOW_LIFETIME = 62000
local RECORD_GRACE = 3600000

local gen = KEYS[1]
local exp = KEYS[2]
local st = KEYS[3]
local rec = KEYS[4]

local n = tonumber(ARGV[8])
if n == nil or n < 1 or n % 1 ~= 0 or #KEYS ~= 4 + n or #ARGV ~= 8 + 6 * n then
  return redis.error_reply('PKERR shape')
end

local member = ARGV[2]
local ttl = tonumber(ARGV[4])
local start = tonumber(ARGV[5])
local tokens = tonumber(ARGV[7])
if ttl == nil or ttl < 1 or start == nil or tokens == nil or tokens < 0 or tokens > MAXINT then
  return redis.error_reply('PKERR range')
end

-- The limits, with their arguments checked once.
local kinds, maxes, amounts = {}, {}, {}
for i = 1, n do
  local base = 9 + 6 * (i - 1)
  local kind = ARGV[base]
  local mx = tonumber(ARGV[base + 1])
  local am = tonumber(ARGV[base + 2])
  if mx == nil or am == nil or mx < 0 or mx > MAXINT or am < 0 or am > MAXINT then
    return redis.error_reply('PKERR range')
  end
  if kind ~= 'g' and kind ~= 'w' then
    return redis.error_reply('PKERR kind')
  end
  kinds[i], maxes[i], amounts[i] = kind, mx, am
end

if redis.call('EXISTS', rec) == 1 then
  return redis.error_reply('PKERR duplicate')
end

-- now(): the server's clock in ms (or the override), and never before the newest second any window of the
-- request has seen: time does not go back in a window.
local now
if ARGV[1] ~= '' then
  now = tonumber(ARGV[1])
  if now == nil then
    return redis.error_reply('PKERR clock')
  end
else
  local t = redis.call('TIME')
  now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
end
local now_s = math.floor(now / 1000)
for i = 1, n do
  if kinds[i] == 'w' then
    local k = KEYS[4 + i]
    local newest = tonumber(redis.call('HGET', k, 'n'))
    if newest ~= nil and newest > now_s then
      now_s = newest
    end
  end
end
if now_s * 1000 > now then
  now = now_s * 1000
end

-- window_count: the sum of the seconds still counted (those after now_s - 61), dropping the ones that left.
local function window_count(k)
  local flat = redis.call('HGETALL', k)
  local total = 0
  local gone = {}
  for i = 1, #flat, 2 do
    if flat[i] ~= 'n' then
      if tonumber(flat[i]) <= now_s - BUCKETS then
        gone[#gone + 1] = flat[i]
      else
        total = total + tonumber(flat[i + 1])
      end
    end
  end
  if #gone > 0 then
    redis.call('HDEL', k, unpack(gone))
  end
  return total
end

-- window_leaves: how long after now enough of the oldest counted seconds have left for need units to be
-- freed, rounded up to a second and kept between 1 s and 61 s.
local function window_leaves(k, need)
  local acc = 0
  for s = now_s - (BUCKETS - 1), now_s do
    local v = redis.call('HGET', k, s)
    if v then
      acc = acc + tonumber(v)
    end
    if acc >= need then
      local d = (s + BUCKETS) * 1000 - now
      d = math.ceil(d / 1000) * 1000
      return math.min(math.max(d, 1000), BUCKETS * 1000)
    end
  end
  return BUCKETS * 1000
end

-- window_reset: the time until the newest counted second leaves; 0 for an empty window.
local function window_reset(k)
  for s = now_s, now_s - (BUCKETS - 1), -1 do
    local v = redis.call('HGET', k, s)
    if v and tonumber(v) ~= 0 then
      return (s + BUCKETS) * 1000 - now
    end
  end
  return 0
end

-- Every limit is examined, in order: the first without room is the refusal and the longest wait over all
-- without room is retry_ms.
local refused = false
local first, first_remaining, first_reset, first_over = 0, 0, 0, 0
local retry = 0
local exhausted = {}
local counted = {}
for i = 1, n do
  local k = KEYS[4 + i]
  local full = false
  local remaining, reset, over, rt = 0, 0, 0, 0
  if kinds[i] == 'g' then
    redis.call('ZREMRANGEBYSCORE', k, '-inf', now)
    local c = redis.call('ZCARD', k)
    if c + 1 > maxes[i] then
      full = true
      remaining = math.max(maxes[i] - c, 0)
      rt = 1000
    end
  else
    local c = window_count(k)
    if c + amounts[i] > MAXINT then
      return redis.error_reply('PKERR range')
    end
    if c + amounts[i] > maxes[i] then
      full = true
      remaining = math.max(maxes[i] - c, 0)
      if amounts[i] > maxes[i] then
        over = 1
        rt = 60000
        reset = window_reset(k)
      else
        rt = window_leaves(k, c + amounts[i] - maxes[i])
        reset = window_reset(k)
      end
    end
  end
  if full then
    if rt > retry then
      retry = rt
    end
    if not refused then
      refused = true
      first, first_remaining, first_reset, first_over = i - 1, remaining, reset, over
    end
  end
end

if refused then
  local out = {1, now, first, first_remaining, retry, first_reset, first_over, #exhausted}
  for j = 1, #exhausted do
    out[#out + 1] = exhausted[j]
  end
  return out
end

-- Taken: the record, the entry in exp, then every counter.
local expires = now + ttl
redis.call('HSET', rec, 'x', expires, 'a', now_s, 'm', math.floor(start / 60), 'q', ARGV[3], 'd', ARGV[6], 'k', tokens)
local desc = {}
for i = 1, n do
  local base = 9 + 6 * (i - 1)
  desc[i] = {k = KEYS[4 + i], t = kinds[i], a = ARGV[base + 2], r = ARGV[base + 3], s = ARGV[base + 4], e = ARGV[base + 5]}
end
redis.call('HSET', rec, 'L', cjson.encode(desc))
redis.call('PEXPIRE', rec, ttl + RECORD_GRACE)
redis.call('ZADD', exp, expires, member)

for i = 1, n do
  local k = KEYS[4 + i]
  if kinds[i] == 'g' then
    redis.call('ZADD', k, expires, member)
    local left = redis.call('PTTL', k)
    if left < ttl then
      redis.call('PEXPIRE', k, ttl)
    end
  else
    if amounts[i] ~= 0 then
      redis.call('HINCRBY', k, now_s, amounts[i])
    end
    redis.call('HSET', k, 'n', now_s)
    redis.call('PEXPIRE', k, WINDOW_LIFETIME)
  end
end

local out = {0, now, expires}
return out
