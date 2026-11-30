-- settle.lua: sprint 8.1, section 5.4. Scaffolding: the body is not written yet.
--
-- Deletes the record, then Memory.finish: the estimate comes from the record, not from the caller. Idempotent by reservation ID.
--
-- KEYS: KEYS[1] is always the generation key P:gen; every key the script touches is passed in, no key name is built here.
--   after gen: gen, exp, m, record, one key per limit
-- ARGV:
--   ARGV[1] clock override in ms, empty in production
--   ARGV[2] mode: s settle, r release, x expire (a release the sweeper asks for)
--   ARGV[3] reservation ID
--   ARGV[4] digest of the limits (must match the record)
--   ARGV[5] actual tokens
--   ARGV[6] number of limits
--   ARGV[7...] per limit, five values: kind, period start, period end, what the request finally counts (a cost: micro; else the tokens or 1), rem (a cost: the rest in 10^-18, else 0)
-- Answers (an array whose first element is the status):
--   [0, at_ms, used...]  what each period counter counts minus what is reserved
--   [3]  the reservation is not outstanding
-- A violated contract is an error reply PKERR <word>.

return redis.error_reply('PKERR unimplemented')
