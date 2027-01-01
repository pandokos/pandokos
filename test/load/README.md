# Load harness

It measures one installation in a way that others can repeat. There are three processes: the driver, Pandokos and a
mock provider. The driver also calls the mock without Pandokos, to show what the harness itself costs. One program holds
the driver and the mock, so that they can run on other hosts than Pandokos:

```
go run ./test/load/cmd/load <command>
```

| Command | What it does |
|---|---|
| `mock` | The provider. It answers the chat operations of the `openai` and `anthropic` families, and `POST /api`, after a fixed time, or as a stream on a fixed schedule. Its answers say how long it kept the call and when it sent each event. It keeps nothing of a request. `GET /stats` counts. Flags set how it behaves |
| `drive calls` | Calls with whole answers at a rate, with open-loop arrivals: a call is sent when it is due, and its time counts from then |
| `drive streams` | A number of streams, opened over a ramp and held through a plateau. The delay of an event needs the mock on the same host as the driver |
| `report <files>` | Prints the tables of the reports and merges the runs of one setup. It exits with 1 when a call failed that the experiment does not expect |
| `machine` | Prints the machine as the report names it |

`drive` reads the callers from `-targets`, a file with a JSON array of `{"url", "headers", "body"}`. It is read once and
never printed. `-pid name=pid` watches the CPU time, memory and sockets of a process of the same host. It writes one
report for each run in `local/load/`, without an address, a name of a tenant or a secret.

A machine whose load is over 0.5 is refused. `FORCE=1` runs anyway, and the report says so. A figure of a busy machine
is not a figure.

## The measured experiments

They run on one host of four CPUs or more, which does nothing else: no test, no build, no lint, and the test databases
idle. Docker is needed.

```
make load-up                            # PostgreSQL that commits durably, PgBouncer, Valkey, on their own ports
make load                               # every experiment, one after the other: more than two hours
make load X=added-latency               # one of them
make load X=limits,organization         # some
make load SHORT=1                       # each for a few seconds, one run: proves that it works, and is not a figure
make load PROFILE=1 X=streams           # the profile build, one run of each setup; not a figure
make load-down                          # stops the services and discards their data
make load-down load-up                  # an empty database again
```

Pandokos is the binary of `make build`, on CPUs 0 and 1 with `GOMAXPROCS=2`; the mock, the driver, the runner and the
containers are on CPUs 2 and 3. Without `taskset` or four CPUs nothing is pinned, and the reports say so. Each
experiment makes its own database and installation. Every setup is run three times, one after the other with the direct
run, and the histograms of the three are merged.

`make load` refuses a load of the last minute over 0.5. Between two runs the load of a minute still holds the run
before, so the runner measures how many CPUs are at work for one second and waits until it is half of one at most, three
minutes at most. `FORCE=1` skips both, and the reports say so.

The reports and the tables are in `local/load/<time of the run>/`: one JSON file for each run, and one `.md` for each
experiment, which is what `load report` prints. With `PROFILE=1` the directory `profiles/` holds a CPU profile of 20 s
and then the heap for each run through Pandokos (`go tool pprof bin/pandokos <file>` reads them; build with
`-tags profile` first). The released binary has no profile code.

### Adding an experiment

1. Write `func name(t *testing.T, x *experiment)` in a file of its group with the build tag `load`.
2. `x.world(t, worldOptions{env: ..., mock: ...})` gives an installation and a mock; `w.tenants.Add` a tenant with a key.
3. `w.measure(t, calls(rate, duration), setup{...}, setup{...})`, or `held(streams, ramp, plateau)` for streams. A setup
   has a variant (its name in the tables), its callers, what of the configuration is not the default, and, if needed,
   something to do before each run.
4. Add it to `experiments` in `experiments_test.go`, and a row to the table below.

## Names

The experiments have names in words. This table says what each one is.

| Name | What |
|---|---|
| `smoke` | `make load-smoke`: a few calls and streams through the built binary and direct. It checks that the counts of the driver, the mock and the usage ledger agree and that the reports are complete. It asserts no time |
| `harness` | X-1. What the harness costs: direct calls only, 100 to 4,000 a second |
| `added-latency` | X-2. A plain call, 2 KB, one tenant, no limit: 100, 500, 1,000 and 2,000 a second, direct and through |
| `limits` | X-3. 500 a second over 20 tenants: rates in memory, the nine limits of the [limits guide](../../docs/operations/limits.md) in memory, and in Valkey |
| `streams` | X-4. 1,000, 2,500 and 5,000 streams at 5 events a second, 1,000 and 5,000 at 20; Pandokos is started again before each run through it |
| `organization` | X-5. 500 a second over 100 tenants of 10 organizations, with limits of the three levels, in Valkey, and calls of the organizations' administration beside |
| `brokered-call` | X-6. Calls through a connection with a bearer credential, 100 and 300 a second |
| `protected-call` | X-7. 20 a second, whole and streamed, prompts of 200 and 6,000 characters: no policy; the people of the scope with a policy of no kinds; six kinds and the person with a stand-in of the recognizer that answers 40 ms late; the same with 20 expressions and 2,000 terms |
| `many-tenants` | X-8. Records of 1,000 tenants: 200 to 2,000 calls a second, with the database near and behind a delay of 1 ms each way. Its own tables `many-tenants-ledger.md` (records written a second, age of the oldest record that is not written, slots of the buffer, 503) and `many-tenants-database.md` (the measured round trip) have the same columns from run to run, to compare two writers; a `.tsv` for each run holds the figures of each second |
| `three-instances` | X-9. Three processes (one with every role, two with `--role gateway`; `reports.rollup_interval` 1h), one Valkey, the PgBouncer of `pgbouncer.ini`, and a driver that goes round them. A run waits up to 10 minutes for a quiet machine, for the first sweep of the worker. `three-instances-limits.md`: the calls admitted under a rule of 200 a day and of 200 a minute, which must be 200. `three-instances-memory.md`: 1,000 calls a second over 1,000 and 10,000 active tenants of nine counters each, the CPU of Valkey, and the bytes for each active tenant beside `500 + 130 w + 800 p + 660 r` of the [replicas guide](../../docs/operations/replicas.md). Its last three columns count the calls answered `503` in the logs of the three processes: refused at once before the limits (in under 100 ms: more first calls than the database serves), refused before the limits after a wait, and refused at the limits because the counter store did not answer |
| `far-key-service` | X-11. A transit key service that answers 0, 5, 50 and 200 ms late, 200 tenants: the first call of a tenant, one at a time and all at once, a warm call, and the calls after the end of `cache.data_key_ttl`. `far-key-service-calls.md`. The gateway asks the service 32 things at a time at most (`vault.kek.transit.max_concurrent_requests`), so 200 first calls at once wait in rounds |
| `cold-start` | X-12. After a start, 500 tenants calling at once; and 200 calls at once on one key that no cache holds. `cold-start-calls.md` has the times and the lookups made for one key, `cold-start-statements.md` how often each query ran. Waits for a connection of a pool are not exposed by the product and are not printed |
| `certificate-binding` | X-10. 200 calls a second with a token bound to the client certificate (RFC 8705) and with a token that is not, over TLS, on kept connections and on a new connection for every call. There is no direct run: the mock serves no TLS |
| `counter-load` | X-13. 500 tenants with a monthly budget and 200 records each in the month (100,000 in all): the first call, whose counter is loaded from the ledger, in one process of every role and with a gateway and a worker apart, where the gateway asks the worker through a list in Valkey. `counter-load-calls.md`. A tenant over its budget must be refused at its first call. It waits a minute for the rollup |

## The experiments on large data

They use the services of `make load-up` and run alone on the machine too. Docker is needed.

```
make load-data                                # every one, one after the other
make load-data X=year-of-usage                # one of them
make load-data X=year-of-usage ROWS=1000000   # with a smaller data set
make load-data SHORT=1                        # 100,000 rows at most: proves that it works, and is not a figure
```

`ROWS` is the number of rows of the data set, in place of the default of each experiment below. The data are made in SQL
(`seed/`), with the triggers off where the events of the rows are not what is measured, or by the code of the product.
Each experiment has a limit of time: over it, it stops, its figure says "more than", and the next one runs. Each makes
its own database and its end drops it. The figures (rows a second, sizes, ages, times) are in the same JSON reports and
tables as the histograms; a query plan is in a file beside them.

The harness reads the CPU time and memory of Pandokos and of the runner, not those of the database. The jobs of the
worker (rollup, deletion, relay) run as they do in an installation, at the intervals named in the reports: the time of a
step of a deletion holds the wait for the next pass of the job.

| Name | What |
|---|---|
| `one-tenant-writers` | X-15. The ledger writer of the product, 1, 4 and 8 at once on one tenant, batches of 500, with and without an event destination: records a second and the writers that wait for the lock of the event stream. 600,000 records in all (`ROWS`). Limit 5 min |
| `event-relay` | X-16. The claim of the relay over 10,000 destinations, one for each of 10,000 tenants and then eight, the most there can be, for each of 1,250: all due, none due, nothing new (due, with every event received) and few due (ten that were claimed last); 50 tenants with 20 events a second each for 3 minutes, with every receiver fast and then with one that takes 5 s: the age of the oldest event not delivered of the fast ones; the retention of half of 1,000,000 events (`ROWS`) by the janitor of the product. The short form takes 1,000 destinations and 20 s of events. Limit 15 min |
| `audit-chain` | X-17. Administration calls that each write one audit row, 1, 8 and 32 at once, on one tenant and on 32, for 30 s each; then the deletion of a tenant with 100,000 audit rows (`ROWS`), whose step "audit" seals the whole chain again in one transaction, beside calls on another tenant. Limit 8 min |
| `year-of-usage` | X-14. A tenant with 10,000,000 records (`ROWS`) over twelve months: the rollup by the worker from nothing, 20 reports of a month and of a year by model and by service account, the counters of the month, and the deletion beside 100 calls a second of another tenant. It needs the disk of the database to have three times the size of the records free (18 GB for the default), and refuses before making anything otherwise. Limit 20 min, and 20 for the deletion |
