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

## Names

The experiments have names in words. This table says what each one is.

| Name | What |
|---|---|
| `smoke` | `make load-smoke`: a few calls and streams through the built binary and direct. It checks that the counts of the driver, the mock and the usage ledger agree and that the reports are complete. It asserts no time |
