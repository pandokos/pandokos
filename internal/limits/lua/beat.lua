-- beat.lua: sprint 8.1, section 5.4. Scaffolding: the body is not written yet.
--
-- Renews or creates the generation (15 s, KEYS[1]); records the caller's heartbeat, safe point and info; removes the members silent for longer than the member lifetime.
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: mem:seen, mem:safe, mem:info
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] instance ID
--   ARGV[3] safe point, Unix s
--   ARGV[4] member info: 1 <version> <digest> <key=fingerprint,...>
--   ARGV[5] member lifetime in ms
-- Answers (an array whose first element is the status):
--   [0, generation, created, server_ms, members, min_safe, digests]  digests: how many different settings digests the members have
-- A violated contract is an error reply PKERR <word>.

return redis.error_reply('PKERR unimplemented')
