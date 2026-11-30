-- foldend.lua: sprint 8.1, section 5.4. Scaffolding: the body is not written yet.
--
-- m.c = max(m.c, the new cut); gives the lease back if the caller holds it.
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: m, lk
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] instance ID
--   ARGV[3] the new cut, Unix s
-- Answers (an array whose first element is the status):
--   [0, cut]
-- A violated contract is an error reply PKERR <word>.

return redis.error_reply('PKERR unimplemented')
