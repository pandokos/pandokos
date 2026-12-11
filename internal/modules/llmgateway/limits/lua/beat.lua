-- beat.lua: sprint 8.1, section 5.4; the role of the caller and the workers, sprint 8.2, section 5.6.
--
-- Renews or creates the generation (15 s, KEYS[1]); records the caller's heartbeat, safe point and info; records the roles of the caller in the member roles (mem:role); removes the members silent for longer than the member lifetime; counts the workers: the members, the caller included, whose roles have w and whose heartbeat is at most 15 s old.
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: mem:seen, mem:safe, mem:info, then KEYS[5] mem:role (the roles of every member)
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] instance ID
--   ARGV[3] safe point, Unix s
--   ARGV[4] member info: 1 <version> <digest> <key=fingerprint,...>
--   ARGV[5] member lifetime in ms
--   ARGV[6] the roles of the caller as letters in the order g, w: g, w or gw
-- Answers (an array whose first element is the status):
--   [0, generation, created, server_ms, members, min_safe, digests, workers]  workers: the live workers, the caller included when it is one; min_safe: the earliest safe point of the other members, 0 when there is none; digests: how many different settings digests the members have
-- A violated contract is an error reply PKERR <word>.

local MAXINT = 9007199254740991
local GENERATION_LIFETIME = 15000
local WORKER_FRESH = 15000

local gen = KEYS[1]
local seen = KEYS[2]
local safe = KEYS[3]
local info = KEYS[4]
local role = KEYS[5]

if #KEYS ~= 5 or #ARGV ~= 6 then
  return redis.error_reply('PKERR shape')
end
local me = ARGV[2]
local safe_s = tonumber(ARGV[3])
local lifetime = tonumber(ARGV[5])
local roles = ARGV[6]
if roles ~= 'g' and roles ~= 'w' and roles ~= 'gw' then
  return redis.error_reply('PKERR range')
end
if me == '' or safe_s == nil or safe_s < 0 or safe_s > MAXINT or lifetime == nil or lifetime < 1 then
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

-- The generation: renewed, or created by the first heartbeat that finds none.
local cur = redis.call('GET', gen)
local created = 0
if not cur then
  cur = string.sub(redis.sha1hex(table.concat({t[1], t[2], me}, ':')), 1, 22)
  redis.call('SET', gen, cur, 'PX', GENERATION_LIFETIME)
  created = 1
else
  redis.call('PEXPIRE', gen, GENERATION_LIFETIME)
end

-- This member, then the members silent for longer than the member lifetime are forgotten.
redis.call('ZADD', seen, now, me)
redis.call('ZADD', safe, safe_s, me)
redis.call('HSET', info, me, ARGV[4])
redis.call('HSET', role, me, roles)
local silent = redis.call('ZRANGEBYSCORE', seen, '-inf', now - lifetime)
for _, who in ipairs(silent) do
  redis.call('ZREM', seen, who)
  redis.call('ZREM', safe, who)
  redis.call('HDEL', info, who)
  redis.call('HDEL', role, who)
end
redis.call('PEXPIRE', seen, lifetime)
redis.call('PEXPIRE', safe, lifetime)
redis.call('PEXPIRE', info, lifetime)
redis.call('PEXPIRE', role, lifetime)

local members = redis.call('ZCARD', seen)
local min_safe = 0
local flat = redis.call('ZRANGE', safe, 0, -1, 'WITHSCORES')
for j = 1, #flat, 2 do
  if flat[j] ~= me then
    min_safe = tonumber(flat[j + 1])
    break
  end
end

-- How many different settings digests the members publish: the third word of each member's info.
local digests = 0
local counted = {}
local all = redis.call('HGETALL', info)
for j = 2, #all, 2 do
  local d = string.match(all[j], '^%S+ %S+ (%S+)')
  if d ~= nil and not counted[d] then
    counted[d] = true
    digests = digests + 1
  end
end

-- The workers: the members whose roles have w and that beat within three heartbeats.
local workers = 0
local fresh = redis.call('ZRANGEBYSCORE', seen, now - WORKER_FRESH, '+inf')
for _, who in ipairs(fresh) do
  local r = redis.call('HGET', role, who)
  if r and string.find(r, 'w', 1, true) then
    workers = workers + 1
  end
end

return {0, cur, created, now, members, min_safe, digests, workers}
