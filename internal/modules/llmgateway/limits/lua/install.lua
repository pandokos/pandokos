-- install.lua: sprint 8.1, section 5.4; the index of tenants to fold, sprint 8.2, section 5.6.
--
-- Creates the tenant's state when it is absent or of another generation (a new epoch, the cut given, s = now); creates each counter that is absent or of another epoch with the base, the cut and the live minutes given; leaves an existing one alone. A cut given behind the cut of an existing state would make counters that the next fold drops with their live minutes (the ledger rows were read up to a cut the tenant has passed): the script then creates nothing and answers 4 with the cut in force, and the caller reads the ledger again up to it. The state is listed in its own hash (x:<counter ID> = period start and end). When the store has no generation yet, install creates it as beat does. On success it adds the tenant to the index of tenants to fold (pt, a sorted set scored with the store's time in seconds), where every worker finds it.
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: KEYS[2] m, KEYS[3] pt (the index of tenants to fold), then the period counters to create, in the order of their arguments
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] instance ID (it seeds a new generation)
--   ARGV[3] the cut, Unix s (a whole minute): the instant the ledger rows were read up to
--   ARGV[4] number of counters
--   ARGV[5] the tenant ID, the member of the index
--   ARGV[6...] per counter: counter ID, period start, period end (Unix s), base (micro, or the count), base rem, the number k of live minutes, then k triples: minute, amount (micro, or the count), rem
-- Answers (an array whose first element is the status):
--   [0, cut_in_force, epoch, created...]  the cut and epoch of the state; created: the positions, from zero, of the counters it created
--   [4, cut_in_force, epoch]  the cut given is behind the state's and a counter would have been created: nothing was changed
-- A violated contract is an error reply PKERR <word>.

local MAXINT = 9007199254740991
local RSCALE = 1000000000000
local GENERATION_LIFETIME = 15000
local STATE_LIFETIME = 3600000
local PERIOD_GRACE = 86400000

local gen = KEYS[1]
local st = KEYS[2]
local pt = KEYS[3]

local n = tonumber(ARGV[4])
if n == nil or n < 0 or n % 1 ~= 0 or #KEYS ~= 3 + n or ARGV[5] == nil or ARGV[5] == '' then
  return redis.error_reply('PKERR shape')
end
local cut = tonumber(ARGV[3])
if cut == nil or cut < 0 or cut > MAXINT or cut % 60 ~= 0 then
  return redis.error_reply('PKERR range')
end

local t = redis.call('TIME')
local now
if ARGV[1] ~= '' then
  now = tonumber(ARGV[1])
  if now == nil then
    return redis.error_reply('PKERR clock')
  end
else
  now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
end
local now_s = math.floor(now / 1000)

-- The generation: the store's, or a new one when it has none (a token from the server's time and this instance).
local cur = redis.call('GET', gen)
if not cur then
  cur = string.sub(redis.sha1hex(table.concat({t[1], t[2], ARGV[2]}, ':')), 1, 22)
  redis.call('SET', gen, cur, 'PX', GENERATION_LIFETIME)
end

-- The tenant's state: kept when it is of this generation, else a new one with a new epoch.
local sv = redis.call('HMGET', st, 'g', 'e', 'c')
local epoch, state_cut
if sv[1] == cur and tonumber(sv[2]) ~= nil and tonumber(sv[3]) ~= nil then
  epoch, state_cut = tonumber(sv[2]), tonumber(sv[3])
  if cut < state_cut then
    -- The rows were read up to a cut the tenant has passed: a counter made from them would be behind the tenant's
    -- cut, and the next fold would drop it with its live minutes. Nothing is created; the caller reads again.
    for i = 1, n do
      if redis.call('HGET', KEYS[3 + i], 'e') ~= tostring(epoch) then
        return {4, state_cut, epoch}
      end
    end
  end
else
  epoch = math.max(now, (tonumber(sv[2]) or 0) + 1)
  state_cut = cut
  redis.call('DEL', st)
  redis.call('HSET', st, 'g', cur, 'e', epoch, 'c', state_cut, 's', now_s)
end
redis.call('PEXPIRE', st, STATE_LIFETIME)

local out = {0, state_cut, epoch}
local at = 6
for i = 1, n do
  local k = KEYS[3 + i]
  local id = ARGV[at]
  local ps, pe = tonumber(ARGV[at + 1]), tonumber(ARGV[at + 2])
  local ba, br = tonumber(ARGV[at + 3]), tonumber(ARGV[at + 4])
  local live = tonumber(ARGV[at + 5])
  if ps == nil or pe == nil or ba == nil or br == nil or live == nil or live < 0 or live % 1 ~= 0
    or ba < 0 or ba > MAXINT or br < 0 or br >= RSCALE then
    return redis.error_reply('PKERR range')
  end
  local first = at + 6
  at = first + 3 * live
  if at > #ARGV + 1 then
    return redis.error_reply('PKERR shape')
  end
  if redis.call('HGET', k, 'e') ~= tostring(epoch) then
    -- Absent, or of another epoch: created from the ledger. An existing counter of this epoch is left alone.
    redis.call('DEL', k)
    redis.call('HSET', k, 'e', epoch, 'c', cut, 'ps', ps, 'pe', pe, 'o', 0)
    if ba ~= 0 then
      redis.call('HSET', k, 'b', ba)
    end
    if br ~= 0 then
      redis.call('HSET', k, 'br', br)
    end
    for j = 0, live - 1 do
      local minute = tonumber(ARGV[first + 3 * j])
      local a, r = tonumber(ARGV[first + 3 * j + 1]), tonumber(ARGV[first + 3 * j + 2])
      if minute == nil or a == nil or r == nil or a < 0 or a > MAXINT or r < 0 or r >= RSCALE then
        return redis.error_reply('PKERR range')
      end
      if a ~= 0 or r ~= 0 then
        redis.call('HSET', k, table.concat({'l:', minute}), a)
        if r ~= 0 then
          redis.call('HSET', k, table.concat({'lr:', minute}), r)
        end
      end
    end
    redis.call('HSET', st, table.concat({'x:', id}), table.concat({ARGV[first - 5], ' ', ARGV[first - 4]}))
    redis.call('PEXPIRE', k, math.max(pe * 1000 - now, 0) + PERIOD_GRACE)
    out[#out + 1] = i - 1
  end
end
redis.call('ZADD', pt, now_s, ARGV[5])
return out
