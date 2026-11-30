-- foldbegin.lua: sprint 8.1, section 5.4. Scaffolding: the body is not written yet.
--
-- Takes the fold lease of the tenant for the caller (60 s) unless another instance holds it.
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: m, lk
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] instance ID
--   ARGV[3] generation
-- Answers (an array whose first element is the status):
--   [0, cut, epoch]
--   [6]  the lease is held by another instance
--   [2]  the tenant has no state in this generation
-- A violated contract is an error reply PKERR <word>.

return redis.error_reply('PKERR unimplemented')
