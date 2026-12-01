-- reserve.lua: sprint 8.1, section 5.4.
--
-- The semantics of Memory.Reserve, line by line: period preconditions, every limit examined in order, then all counters written atomically or nothing. Concurrency limits (g) are sorted sets of reservation entries with their expiry; rate limits (w) are windows of 61 buckets of one second, on the server's clock; period limits (p, and c for a cost) are counters of the tenant's period state, a base from the ledger plus the minutes since the cut.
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
--   ARGV[9...] per limit, six values: kind (g concurrency, w window, p period, c period of a cost), maximum (a cost: millionths), amount (a cost: micro), rem (a cost: the rest in 10^-18, else 0), period start, period end (Unix s; 0 for a rate limit)
-- Answers (an array whose first element is the status):
--   [0, at_ms, expires_ms, counted...]  taken; counted: what each period counter now counts, one integer, two (micro, rem) for a cost
--   [1, at_ms, first, remaining, retry_ms, reset_ms, over, n, index...]  refused; the indexes are those of the period limits without room
--   [2, n, index...]  a period counter is not loaded
--   [5]  the request starts before the cut
-- A violated contract is an error reply PKERR <word>.

local MAXINT = 9007199254740991
local RSCALE = 1000000000000
local BUCKETS = 61
local WINDOW_LIFETIME = 62000
local RECORD_GRACE = 3600000
local STATE_LIFETIME = 3600000
local PERIOD_GRACE = 86400000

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
local kinds, maxes, amounts, rems, starts, ends = {}, {}, {}, {}, {}, {}
local periods = 0
for i = 1, n do
  local base = 9 + 6 * (i - 1)
  local kind = ARGV[base]
  local mx = tonumber(ARGV[base + 1])
  local am = tonumber(ARGV[base + 2])
  local rm = tonumber(ARGV[base + 3])
  local ps = tonumber(ARGV[base + 4])
  local pe = tonumber(ARGV[base + 5])
  if mx == nil or am == nil or rm == nil or ps == nil or pe == nil
    or mx < 0 or mx > MAXINT or am < 0 or am > MAXINT or rm < 0 or rm >= RSCALE then
    return redis.error_reply('PKERR range')
  end
  if kind ~= 'g' and kind ~= 'w' and kind ~= 'p' and kind ~= 'c' then
    return redis.error_reply('PKERR kind')
  end
  if kind == 'g' or kind == 'w' then
    if rm ~= 0 then
      return redis.error_reply('PKERR range')
    end
  else
    periods = periods + 1
  end
  kinds[i], maxes[i], amounts[i], rems[i], starts[i], ends[i] = kind, mx, am, rm, ps, pe
end

if redis.call('EXISTS', rec) == 1 then
  return redis.error_reply('PKERR duplicate')
end

-- cadd, csub and ccmp: the pairs of section 5.5. A value is (a, r): a whole millionths (a count for a request or
-- token counter), r in units of 10^-18 below 10^12; value = a x 10^-6 + r x 10^-18. A pair is normalised: r is in
-- [0, 10^12) whatever the sign of a.
local function cadd(a1, r1, a2, r2)
  local r = r1 + r2
  local a = a1 + a2
  if r >= RSCALE then
    r = r - RSCALE
    a = a + 1
  end
  return a, r
end

local function csub(a1, r1, a2, r2)
  local r = r1 - r2
  local a = a1 - a2
  if r < 0 then
    r = r + RSCALE
    a = a - 1
  end
  return a, r
end

local function ccmp(a1, r1, a2, r2)
  if a1 ~= a2 then
    if a1 < a2 then
      return -1
    end
    return 1
  end
  if r1 ~= r2 then
    if r1 < r2 then
      return -1
    end
    return 1
  end
  return 0
end

-- The period counters, read once: its epoch and cut, and what it counts (base plus the live minutes).
local state_gen, state_epoch, state_cut
local counter_ok, counter_cut, counted_a, counted_r = {}, {}, {}, {}
if periods > 0 then
  local cur = redis.call('GET', gen)
  local sv = redis.call('HMGET', st, 'g', 'e', 'c')
  state_gen, state_epoch, state_cut = sv[1], sv[2], tonumber(sv[3])
  if not cur or state_gen ~= cur or state_cut == nil then
    -- No state of this generation: every period counter must be loaded.
    local out = {2, periods}
    for i = 1, n do
      if kinds[i] == 'p' or kinds[i] == 'c' then
        out[#out + 1] = i - 1
      end
    end
    return out
  end
  for i = 1, n do
    if kinds[i] == 'p' or kinds[i] == 'c' then
      local k = KEYS[4 + i]
      local flat = redis.call('HGETALL', k)
      local h = {}
      for j = 1, #flat, 2 do
        h[flat[j]] = flat[j + 1]
      end
      counter_ok[i] = h['e'] == state_epoch
      local ca, cr = 0, 0
      if counter_ok[i] then
        counter_cut[i] = tonumber(h['c']) or state_cut
        ca, cr = tonumber(h['b']) or 0, tonumber(h['br']) or 0
        for f, v in pairs(h) do
          local p2, p3 = string.sub(f, 1, 2), string.sub(f, 1, 3)
          if p2 == 'l:' then
            ca = ca + tonumber(v)
          elseif p3 == 'lr:' then
            cr = cr + tonumber(v)
          end
        end
        local carry = math.floor(cr / RSCALE)
        ca, cr = ca + carry, cr - carry * RSCALE
        if ca > MAXINT then
          return redis.error_reply('PKERR range')
        end
      end
      counted_a[i], counted_r[i] = ca, cr
    end
  end
  -- A request that starts before the cut of the tenant, or of a counter it would touch, is not counted here.
  if start < state_cut then
    return {5}
  end
  for i = 1, n do
    if counter_ok[i] and start < counter_cut[i] then
      return {5}
    end
  end
  -- A counter that does not exist and whose period started before the cut holds requests the store never saw.
  local missing = {}
  for i = 1, n do
    if (kinds[i] == 'p' or kinds[i] == 'c') and not counter_ok[i] and starts[i] < state_cut then
      missing[#missing + 1] = i - 1
    end
  end
  if #missing > 0 then
    local out = {2, #missing}
    for j = 1, #missing do
      out[#out + 1] = missing[j]
    end
    return out
  end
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
-- put writes a pair into the fields f (whole) and fr (remainder) of the hash k; a zero is no field (as in settle).
local function put(k, f, fr, a, r)
  if a ~= 0 or r ~= 0 then
    redis.call('HSET', k, f, a)
    if r ~= 0 then
      redis.call('HSET', k, fr, r)
    else
      redis.call('HDEL', k, fr)
    end
  else
    redis.call('HDEL', k, f, fr)
  end
end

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
  elseif kinds[i] == 'w' then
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
  elseif maxes[i] ~= 0 then
    -- A period limit: a maximum of 0 never refuses.
    local sa, sr = cadd(counted_a[i], counted_r[i], amounts[i], rems[i])
    if sa > MAXINT then
      return redis.error_reply('PKERR range')
    end
    if ccmp(sa, sr, maxes[i], 0) > 0 then
      full = true
      -- What is left, floored to whole millionths (the pair is normalised: its a is the floor) and never negative.
      local ra = csub(maxes[i], 0, counted_a[i], counted_r[i])
      remaining = math.max(ra, 0)
      if ccmp(amounts[i], rems[i], maxes[i], 0) > 0 then
        over = 1
      end
      local d = ends[i] * 1000 - now
      rt = math.max(math.ceil(d / 1000) * 1000, 1000)
      reset = rt
      exhausted[#exhausted + 1] = i - 1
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
local epoch = ''
if periods > 0 then
  epoch = state_epoch
end
local cur_gen = redis.call('GET', gen)
if not cur_gen then
  cur_gen = ''
end
redis.call('HSET', rec, 'x', expires, 'a', now_s, 'm', math.floor(start / 60), 'q', ARGV[3], 'd', ARGV[6], 'k', tokens, 'g', cur_gen, 'E', epoch)
local desc = {}
for i = 1, n do
  local base = 9 + 6 * (i - 1)
  desc[i] = {k = KEYS[4 + i], t = kinds[i], a = ARGV[base + 2], r = ARGV[base + 3], s = ARGV[base + 4], e = ARGV[base + 5]}
end
redis.call('HSET', rec, 'L', cjson.encode(desc))
redis.call('PEXPIRE', rec, ttl + RECORD_GRACE)
redis.call('ZADD', exp, expires, member)

local minute = math.floor(start / 60)
local out = {0, now, expires}
for i = 1, n do
  local k = KEYS[4 + i]
  if kinds[i] == 'g' then
    redis.call('ZADD', k, expires, member)
    local left = redis.call('PTTL', k)
    if left < ttl then
      redis.call('PEXPIRE', k, ttl)
    end
  elseif kinds[i] == 'w' then
    if amounts[i] ~= 0 then
      redis.call('HINCRBY', k, now_s, amounts[i])
    end
    redis.call('HSET', k, 'n', now_s)
    redis.call('PEXPIRE', k, WINDOW_LIFETIME)
  else
    if not counter_ok[i] then
      -- Born empty, with the epoch and the cut of the tenant's state (a counter of another epoch is replaced).
      redis.call('DEL', k)
      redis.call('HSET', k, 'e', state_epoch, 'c', state_cut, 'ps', starts[i], 'pe', ends[i], 'o', 0)
      local at = string.find(k, '}:p:', 1, true)
      if at == nil then
        return redis.error_reply('PKERR key')
      end
      redis.call('HSET', st, table.concat({'x:', string.sub(k, at + 4)}), table.concat({ARGV[9 + 6 * (i - 1) + 4], ' ', ARGV[9 + 6 * (i - 1) + 5]}))
    end
    local lf = table.concat({'l:', minute})
    local lrf = table.concat({'lr:', minute})
    local rf = table.concat({'r:', minute})
    local rrf = table.concat({'rr:', minute})
    local mv = redis.call('HMGET', k, lf, lrf, rf, rrf)
    local la, lr = cadd(tonumber(mv[1]) or 0, tonumber(mv[2]) or 0, amounts[i], rems[i])
    local ra, rr = cadd(tonumber(mv[3]) or 0, tonumber(mv[4]) or 0, amounts[i], rems[i])
    if la > MAXINT or ra > MAXINT then
      return redis.error_reply('PKERR range')
    end
    put(k, lf, lrf, la, lr)
    put(k, rf, rrf, ra, rr)
    redis.call('HINCRBY', k, 'o', 1)
    redis.call('PEXPIRE', k, math.max(ends[i] * 1000 - now, 0) + PERIOD_GRACE)
    local ca, cr = cadd(counted_a[i], counted_r[i], amounts[i], rems[i])
    out[#out + 1] = ca
    if kinds[i] == 'c' then
      out[#out + 1] = cr
    end
  end
end
if periods > 0 then
  redis.call('PEXPIRE', st, STATE_LIFETIME)
end
return out
