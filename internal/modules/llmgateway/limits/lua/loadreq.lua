-- loadreq.lua: sprint 8.2, section 5.6.
--
-- Pushes a request to load period counters at the tail of the queue of load requests (a list, the queue the workers pop), unless the queue is full; renews the lifetime of the list. The request is opaque text here: the worker that pops it checks it.
--
-- KEYS: the only script whose KEYS[1] is the queue P:lq: in every other script KEYS[1] is always the generation key P:gen; the queue holds requests, not counters, so there is no generation key here. Every key the script touches is passed in, no key name is built here.
-- ARGV:
--   ARGV[1] the request
--   ARGV[2] the maximum length of the queue
--   ARGV[3] the lifetime of the list in ms
-- Answers (an array whose first element is the status):
--   [0, length]  pushed; length is the length of the queue after the push
--   [7, length]  the queue is full: nothing was pushed
-- A violated contract is an error reply PKERR <word>.

local queue = KEYS[1]

if #KEYS ~= 1 or #ARGV ~= 3 then
  return redis.error_reply('PKERR shape')
end
local max = tonumber(ARGV[2])
local life = tonumber(ARGV[3])
if ARGV[1] == '' or max == nil or max < 1 or max % 1 ~= 0 or life == nil or life < 1 or life % 1 ~= 0 then
  return redis.error_reply('PKERR range')
end

local len = redis.call('LLEN', queue)
if len >= max then
  redis.call('PEXPIRE', queue, life)
  return {7, len}
end
len = redis.call('RPUSH', queue, ARGV[1])
redis.call('PEXPIRE', queue, life)
return {0, len}
