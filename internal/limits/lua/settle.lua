-- settle.lua: sprint 8.1, section 5.4.
--
-- Deletes the record, then Memory.finish: the estimate comes from the record, not from the caller. Idempotent by reservation ID: a record that is not there answers 3 and changes nothing.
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
--   [0, at_ms, used...]  what each period counter counts minus what is reserved
--   [3]  the reservation is not outstanding
-- A violated contract is an error reply PKERR <word>.

local MAXINT = 9007199254740991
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

local fields = redis.call('HMGET', rec, 'a', 'm', 'd', 'L')
if not fields[3] then
  return {3}
end
if fields[3] ~= ARGV[4] then
  return redis.error_reply('PKERR digest')
end
local desc = cjson.decode(fields[4])
if #desc ~= n then
  return redis.error_reply('PKERR shape')
end
local admitted = tonumber(fields[1])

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
local actual = {}
for i = 1, n do
  local base = 7 + 5 * (i - 1)
  local kind = ARGV[base]
  local v = tonumber(ARGV[base + 3])
  if v == nil or v < 0 or v > MAXINT then
    return redis.error_reply('PKERR range')
  end
  if kind ~= desc[i].t then
    return redis.error_reply('PKERR kind')
  end
  actual[i] = v
end

redis.call('DEL', rec)
redis.call('ZREM', exp, member)

for i = 1, n do
  local k = KEYS[4 + i]
  if desc[i].t == 'g' then
    redis.call('ZREM', k, member)
  else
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
  end
end

return {0, now}
