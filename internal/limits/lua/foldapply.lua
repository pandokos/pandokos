-- foldapply.lua: sprint 8.1, section 5.4. Scaffolding: the body is not written yet.
--
-- Needs the caller's lease and the epoch given. Per counter, only if its cut equals the cut expected: b += delta, the fields l: and r: of minutes before the new cut are deleted, c = the new cut (compare-and-set: a second fold of the same interval changes nothing).
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: m, lk, up to 64 period counters
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] instance ID
--   ARGV[3] epoch
--   ARGV[4] the new cut, Unix s
--   ARGV[5] per counter: the cut expected, the delta (requests or tokens, or micro and rem)
-- Answers (an array whose first element is the status):
--   [0, status...]  per counter 0, 4 or 2
--   [6]  the lease is not the caller's
-- A violated contract is an error reply PKERR <word>.

return redis.error_reply('PKERR unimplemented')
