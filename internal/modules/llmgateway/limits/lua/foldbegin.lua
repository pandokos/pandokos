-- foldbegin.lua: sprint 8.1, section 5.4.
--
-- Takes the fold lease of the tenant for the caller (the lifetime given) unless another instance holds it; the caller that holds it already renews it. Answers with the tenant's cut and epoch, or that the tenant has no state of this generation, in which case it also removes the tenant from the index of tenants to fold (pt), which install fills (sprint 8.2, section 5.6).
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: m, lk, pt (the index of tenants to fold)
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] instance ID
--   ARGV[3] lease lifetime in ms
--   ARGV[4] the tenant ID, the member of the index
-- Answers (an array whose first element is the status):
--   [0, cut, epoch]
--   [6]  the lease is held by another instance
--   [2]  the tenant has no state in this generation
-- A violated contract is an error reply PKERR <word>.

local gen = KEYS[1]
local st = KEYS[2]
local lk = KEYS[3]
local pt = KEYS[4]

if #KEYS ~= 4 or #ARGV ~= 4 or ARGV[4] == '' then
  return redis.error_reply('PKERR shape')
end
local me = ARGV[2]
local lease = tonumber(ARGV[3])
if me == '' or lease == nil or lease < 1 or lease % 1 ~= 0 then
  return redis.error_reply('PKERR range')
end

local cur = redis.call('GET', gen)
local sv = redis.call('HMGET', st, 'g', 'e', 'c')
local epoch, cut = tonumber(sv[2]), tonumber(sv[3])
if not cur or sv[1] ~= cur or epoch == nil or cut == nil then
  redis.call('ZREM', pt, ARGV[4])
  return {2}
end

if redis.call('SET', lk, me, 'NX', 'PX', lease) then
  return {0, cut, epoch}
end
if redis.call('GET', lk) == me then
  redis.call('PEXPIRE', lk, lease)
  return {0, cut, epoch}
end
return {6}
