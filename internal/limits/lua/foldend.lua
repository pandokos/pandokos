-- foldend.lua: sprint 8.1, section 5.4.
--
-- m.c = max(m.c, the new cut): the cut of a tenant only grows. Gives the lease back if the caller holds it. It does not renew the state: only a use does, so that a tenant nobody serves loses its state an hour later.
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: m, lk
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] instance ID
--   ARGV[3] the new cut, Unix s
-- Answers (an array whose first element is the status):
--   [0, cut]  the cut of the state now, 0 when the tenant has none
-- A violated contract is an error reply PKERR <word>.

local st = KEYS[2]
local lk = KEYS[3]

if #KEYS ~= 3 or #ARGV ~= 3 then
  return redis.error_reply('PKERR shape')
end
local me = ARGV[2]
local newcut = tonumber(ARGV[3])
if me == '' or newcut == nil or newcut < 0 or newcut % 60 ~= 0 then
  return redis.error_reply('PKERR range')
end

local cut = tonumber(redis.call('HGET', st, 'c'))
if cut ~= nil then
  if newcut > cut then
    redis.call('HSET', st, 'c', newcut)
    cut = newcut
  end
else
  cut = 0
end
if redis.call('GET', lk) == me then
  redis.call('DEL', lk)
end
return {0, cut}
