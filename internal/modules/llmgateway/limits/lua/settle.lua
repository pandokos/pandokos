-- settle.lua: sprint 8.1, section 5.4.
--
-- Deletes the record, then Memory.finish: the estimate comes from the record, not from the caller. Idempotent by reservation ID: a record that is not there answers 3 and changes nothing. A record taken in another generation of the store answers 3 too and leaves windows and period counters alone (what it counted was lost with that generation, and the ledger holds the request), but the request has ended: its entries in the concurrency sets and in exp, and the record, are removed.
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: exp, m, record, one key per limit
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] mode: s settle, r release, x expire (a release the sweeper asks for)
--   ARGV[3] the reservation's entry in exp and in the concurrency sets: <tenant>/<reservation ID>
--   ARGV[4] digest of the limits (must match the record)
--   ARGV[5] actual tokens
--   ARGV[6] number of limits
--   ARGV[7...] per limit, five values: kind, period start, period end, what the request finally counts (a cost: micro; else the tokens or 1), rem (a cost: the rest in 10^-18, else 0)
-- Answers (an array whose first element is the status):
--   [0, at_ms, used...]  what each period counter counts minus what is reserved, one integer, two (micro, rem) for a cost
--   [3]  the reservation is not outstanding
-- A violated contract is an error reply PKERR <word>.

local MAXINT = 9007199254740991
local RSCALE = 1000000000000
local BUCKETS = 61
local WINDOW_LIFETIME = 62000

local gen = KEYS[1]
local exp = KEYS[2]
local st = KEYS[3]
local rec = KEYS[4]

local n = tonumber(ARGV[6])
if n == nil or n < 1 or n % 1 ~= 0 or #KEYS ~= 4 + n or #ARGV ~= 6 + 5 * n then
  return redis.error_reply('PKERR shape')
end

local mode = ARGV[2]
if mode ~= 's' and mode ~= 'r' and mode ~= 'x' then
  return redis.error_reply('PKERR mode')
end
local member = ARGV[3]

local fields = redis.call('HMGET', rec, 'a', 'm', 'd', 'L', 'g', 'E')
if not fields[3] then
  return {3}
end
if fields[3] ~= ARGV[4] then
  return redis.error_reply('PKERR digest')
end
-- A reservation taken in another generation of the store is not outstanding: what it counted was lost with
-- that generation, and the ledger holds the request.
local cur = redis.call('GET', gen)
if not cur then
  cur = ''
end
local desc = cjson.decode(fields[4])
if #desc ~= n then
  return redis.error_reply('PKERR shape')
end
if fields[5] ~= '' and fields[5] ~= cur then
  -- The request has ended all the same: its slots are freed now, not at the reservation's expiry.
  for i = 1, n do
    if desc[i].t == 'g' then
      redis.call('ZREM', KEYS[4 + i], member)
    end
  end
  redis.call('DEL', rec)
  redis.call('ZREM', exp, member)
  return {3}
end
local admitted = tonumber(fields[1])
local minute = tonumber(fields[2])
local epoch = fields[6]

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

-- The limits' arguments are checked before anything is written.
local actual, actual_rem = {}, {}
for i = 1, n do
  local base = 7 + 5 * (i - 1)
  local kind = ARGV[base]
  local v = tonumber(ARGV[base + 3])
  local rm = tonumber(ARGV[base + 4])
  if v == nil or rm == nil or v < 0 or v > MAXINT or rm < 0 or rm >= RSCALE then
    return redis.error_reply('PKERR range')
  end
  if kind ~= desc[i].t then
    return redis.error_reply('PKERR kind')
  end
  actual[i], actual_rem[i] = v, rm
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

-- put writes a pair into the fields f (whole) and fr (remainder) of the hash k; a zero is no field.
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

redis.call('DEL', rec)
redis.call('ZREM', exp, member)

local lf, lrf, rf, rrf
if minute ~= nil then
  lf = table.concat({'l:', minute})
  lrf = table.concat({'lr:', minute})
  rf = table.concat({'r:', minute})
  rrf = table.concat({'rr:', minute})
end

for i = 1, n do
  local k = KEYS[4 + i]
  local kind = desc[i].t
  if kind == 'g' then
    redis.call('ZREM', k, member)
  elseif kind == 'w' then
    -- A rate window: the admission second is corrected by actual minus estimate (release: minus the
    -- estimate) while it is still counted. Settling a request window changes nothing (actual = estimate).
    local est = tonumber(desc[i].a)
    local delta = actual[i] - est
    if mode ~= 's' then
      delta = -est
    end
    if delta ~= 0 then
      local exists = redis.call('EXISTS', k) == 1
      if exists or delta > 0 then
        local newest = now_s
        local old = tonumber(redis.call('HGET', k, 'n'))
        if old ~= nil and old > newest then
          newest = old
        end
        local s = math.min(admitted, newest)
        if old == nil or newest > old then
          redis.call('HSET', k, 'n', newest)
        end
        if newest - s < BUCKETS then
          local v = redis.call('HINCRBY', k, s, delta)
          if v == 0 then
            redis.call('HDEL', k, s)
          end
        end
        redis.call('PEXPIRE', k, WINDOW_LIFETIME)
      end
    end
  elseif epoch ~= '' and minute ~= nil then
    -- A period counter, if it is still the one the reservation was taken in and the minute of the request
    -- is not before its cut: the live minute and the reserved minute give the estimate back, the actual
    -- amount replaces it. Otherwise the ledger has the request and nothing is changed.
    local ch = redis.call('HMGET', k, 'e', 'c')
    if ch[1] == epoch then
      redis.call('HINCRBY', k, 'o', -1)
      local cut = tonumber(ch[2])
      if cut ~= nil and minute >= math.floor(cut / 60) then
        local ea, er = tonumber(desc[i].a), tonumber(desc[i].r)
        local aa, ar = actual[i], actual_rem[i]
        if mode ~= 's' then
          aa, ar = 0, 0
        end
        local mv = redis.call('HMGET', k, lf, lrf, rf, rrf)
        local da, dr = csub(aa, ar, ea, er)
        local la, lr = cadd(tonumber(mv[1]) or 0, tonumber(mv[2]) or 0, da, dr)
        local ra, rr = csub(tonumber(mv[3]) or 0, tonumber(mv[4]) or 0, ea, er)
        if la > MAXINT or la < -MAXINT then
          return redis.error_reply('PKERR range')
        end
        put(k, lf, lrf, la, lr)
        put(k, rf, rrf, ra, rr)
      end
    end
  end
end

-- What each period counter counts minus what is reserved (never below zero), for the thresholds.
local out = {0, now}
for i = 1, n do
  local kind = desc[i].t
  if kind == 'p' or kind == 'c' then
    local ua, ur = 0, 0
    if epoch ~= '' then
      local k = KEYS[4 + i]
      local flat = redis.call('HGETALL', k)
      local h = {}
      for j = 1, #flat, 2 do
        h[flat[j]] = flat[j + 1]
      end
      if h['e'] == epoch then
        local ca, cr = tonumber(h['b']) or 0, tonumber(h['br']) or 0
        local ra, rr = 0, 0
        for f, v in pairs(h) do
          local p2, p3 = string.sub(f, 1, 2), string.sub(f, 1, 3)
          if p2 == 'l:' then
            ca = ca + tonumber(v)
          elseif p3 == 'lr:' then
            cr = cr + tonumber(v)
          elseif p2 == 'r:' then
            ra = ra + tonumber(v)
          elseif p3 == 'rr:' then
            rr = rr + tonumber(v)
          end
        end
        local carry = math.floor(cr / RSCALE)
        ca, cr = ca + carry, cr - carry * RSCALE
        carry = math.floor(rr / RSCALE)
        ra, rr = ra + carry, rr - carry * RSCALE
        ua, ur = csub(ca, cr, ra, rr)
        if ua < 0 then
          ua, ur = 0, 0
        end
      end
    end
    out[#out + 1] = ua
    if kind == 'c' then
      out[#out + 1] = ur
    end
  end
end
return out
