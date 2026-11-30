-- rebase.lua: sprint 8.1, section 5.4.
--
-- Needs the caller's lease and the epoch given. Per counter, only if its cut equals the cut expected: b = the value given (the ledger's sum for the period up to that cut). A rebase made on a cut that has moved since changes nothing.
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: m, lk, up to 64 period counters
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] instance ID
--   ARGV[3] epoch
--   ARGV[4...] per counter, three values: the cut expected (Unix s), the base (a count, or micro) and its rem (10^-18; 0 for a count)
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
if n < 0 or n > 64 or #ARGV ~= 3 + 3 * n then
  return redis.error_reply('PKERR shape')
end
local me = ARGV[2]
local epoch = ARGV[3]
if me == '' or epoch == '' then
  return redis.error_reply('PKERR range')
end

if redis.call('GET', lk) ~= me then
  return {6}
end
redis.call('PEXPIRE', lk, FOLD_LEASE)

local cur = redis.call('GET', gen)
local sv = redis.call('HMGET', st, 'g', 'e')
local live = cur ~= false and sv[1] == cur and sv[2] == epoch

local out = {0}
for i = 1, n do
  local k = KEYS[3 + i]
  local at = 4 + 3 * (i - 1)
  local want = tonumber(ARGV[at])
  local ba, br = tonumber(ARGV[at + 1]), tonumber(ARGV[at + 2])
  if want == nil or ba == nil or br == nil or want < 0 or ba < 0 or ba > MAXINT or br < 0 or br >= RSCALE then
    return redis.error_reply('PKERR range')
  end
  local status = 2
  if live then
    local ch = redis.call('HMGET', k, 'e', 'c')
    if ch[1] == epoch then
      if tonumber(ch[2]) == want then
        redis.call('HSET', k, 'b', ba)
        if br ~= 0 then
          redis.call('HSET', k, 'br', br)
        else
          redis.call('HDEL', k, 'br')
        end
        status = 0
      else
        status = 4
      end
    end
  end
  out[#out + 1] = status
end
return out
