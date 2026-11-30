-- install.lua: sprint 8.1, section 5.4. Scaffolding: the body is not written yet.
--
-- Creates the tenant's state when it is absent or of another generation (a new epoch, the cut given, s = now); creates each counter that is absent or of another epoch with the base, the cut and the live minutes given; leaves an existing one alone.
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: m, ix, the period counters to create
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] generation
--   ARGV[3] the cut, Unix s
--   ARGV[4] per counter: epoch fields, base, the live minutes
-- Answers (an array whose first element is the status):
--   [0, cut_in_force, epoch, created...]
-- A violated contract is an error reply PKERR <word>.

return redis.error_reply('PKERR unimplemented')
