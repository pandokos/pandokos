-- foldapply.lua: sprint 8.1, section 5.4.
--
-- Needs the caller's lease and the epoch given. Per counter, only if its cut equals the cut expected and is before the new cut: b += delta, the fields l:, lr:, r: and rr: of minutes before the new cut are deleted, c = the new cut (compare-and-set: a second fold of the same interval changes nothing). A counter whose cut is before the cut of the tenant's state missed an interval nobody can give it: it is deleted, and loaded again from the ledger at the next request.
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: m, lk, up to 64 period counters
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] instance ID
--   ARGV[3] epoch
--   ARGV[4] the new cut, Unix s
--   ARGV[5...] per counter, three values: the cut expected (Unix s), the delta (a count, or micro) and its rem (10^-18; 0 for a count)
-- Answers (an array whose first element is the status):
--   [0, status...]  per counter 0, 4 or 2
--   [6]  the lease is not the caller's
-- A violated contract is an error reply PKERR <word>.

local MAXINT = 9007199254740991
local RSCALE = 1000000000000
local FOLD_LEASE = 60000

local gen = KEYS[1]
local st = KEYS[2]
local lk = KEYS[3]

local n = #KEYS - 3
if n < 0 or n > 64 or #ARGV ~= 4 + 3 * n then
  return redis.error_reply('PKERR shape')
end
local me = ARGV[2]
local epoch = ARGV[3]
local newcut = tonumber(ARGV[4])
if me == '' or epoch == '' or newcut == nil or newcut < 0 or newcut % 60 ~= 0 then
  return redis.error_reply('PKERR range')
end

-- cadd: the pairs of section 5.5 (a whole millionths or a count, r in units of 10^-18 below 10^12).
local function cadd(a1, r1, a2, r2)
  local r = r1 + r2
  local a = a1 + a2
  if r >= RSCALE then
    r = r - RSCALE
    a = a + 1
  end
  return a, r
end

if redis.call('GET', lk) ~= me then
  return {6}
end
redis.call('PEXPIRE', lk, FOLD_LEASE)

local cur = redis.call('GET', gen)
local sv = redis.call('HMGET', st, 'g', 'e', 'c')
local live = cur ~= false and sv[1] == cur and sv[2] == epoch
local state_cut = tonumber(sv[3])
if live and state_cut == nil then
  return redis.error_reply('PKERR state')
end
local newminute = math.floor(newcut / 60)

local out = {0}
for i = 1, n do
  local k = KEYS[3 + i]
  local at = 5 + 3 * (i - 1)
  local want = tonumber(ARGV[at])
  local da, dr = tonumber(ARGV[at + 1]), tonumber(ARGV[at + 2])
  if want == nil or da == nil or dr == nil or want < 0 or da < 0 or da > MAXINT or dr < 0 or dr >= RSCALE then
    return redis.error_reply('PKERR range')
  end
  local flat = redis.call('HGETALL', k)
  local h = {}
  for j = 1, #flat, 2 do
    h[flat[j]] = flat[j + 1]
  end
  local status = 2
  if live and h['e'] == epoch then
    local c = tonumber(h['c'])
    if c == nil then
      return redis.error_reply('PKERR counter')
    end
    if c < state_cut then
      -- Behind the tenant's cut: the interval between is in nobody's hands. Dropped, it is loaded again.
      local pos = string.find(k, '}:p:', 1, true)
      if pos == nil then
        return redis.error_reply('PKERR key')
      end
      redis.call('DEL', k)
      redis.call('HDEL', st, table.concat({'x:', string.sub(k, pos + 4)}))
    elseif c ~= want or newcut <= c then
      status = 4
    else
      local ba, br = cadd(tonumber(h['b']) or 0, tonumber(h['br']) or 0, da, dr)
      if ba > MAXINT then
        return redis.error_reply('PKERR range')
      end
      redis.call('HSET', k, 'b', ba)
      if br ~= 0 then
        redis.call('HSET', k, 'br', br)
      else
        redis.call('HDEL', k, 'br')
      end
      for f, _ in pairs(h) do
        local p2, p3 = string.sub(f, 1, 2), string.sub(f, 1, 3)
        local minute
        if p2 == 'l:' or p2 == 'r:' then
          minute = tonumber(string.sub(f, 3))
        elseif p3 == 'lr:' or p3 == 'rr:' then
          minute = tonumber(string.sub(f, 4))
        end
        if minute ~= nil and minute < newminute then
          redis.call('HDEL', k, f)
        end
      end
      redis.call('HSET', k, 'c', newcut)
      status = 0
    end
  end
  out[#out + 1] = status
end
return out
