-- leave.lua: sprint 8.1, section 5.4.
--
-- Removes the caller from the members: its heartbeat, its safe point, its info and its role.
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: mem:seen, mem:safe, mem:info, mem:role
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] instance ID
-- Answers (an array whose first element is the status):
--   [0]
-- A violated contract is an error reply PKERR <word>.

local seen = KEYS[2]
local safe = KEYS[3]
local info = KEYS[4]
local role = KEYS[5]

if #KEYS ~= 5 or #ARGV ~= 2 or ARGV[2] == '' then
  return redis.error_reply('PKERR shape')
end

redis.call('ZREM', seen, ARGV[2])
redis.call('ZREM', safe, ARGV[2])
redis.call('HDEL', info, ARGV[2])
redis.call('HDEL', role, ARGV[2])
return {0}
