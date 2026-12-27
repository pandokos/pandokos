# The load balancer

What a load balancer in front of several Pandokos instances must do, why, and how the two that the repository
ships and tests do it: **HAProxy 3.5** and **Traefik v3.8**. Use it to configure either one in production, or to
judge a third (section 5). The instances are [described here](replicas.md); the Compose reference is in
`deploy/compose/replicas` ([Compose guide](compose.md#three-replicas-behind-a-load-balancer)). Decisions:
[ADR 0079](../adr/0079-replicas-behind-a-load-balancer.md).

Pandokos streams model responses that last minutes, so a load balancer that is fine for short requests can be
wrong here: it can pile long streams on one instance, buffer a stream until it ends, cut what the product would
have finished, or resend a request that already reached a provider. The ten requirements below are the contract;
both configurations of the reference implement them, a repository test reads the files against the table and a
Compose test per load balancer runs them (CI only).

## 1. The ten requirements

<a id="the-ten-requirements"></a>

| # | Requirement | HAProxy 3.5 | Traefik v3.8 |
|---|---|---|---|
| 1 | Send a new request to the instance with the fewest requests in flight | `balance leastconn` | `strategy: p2c`: the closest Traefik has (section 3) |
| 2 | An active health check on `GET /readyz` over TLS, every 2 s, out after 2 failures, in after 2 successes | `option httpchk GET /readyz`, `check inter 2s fall 2 rise 2` | `healthCheck` with `path: /readyz`, `scheme: https`, `interval: 2s`, `timeout: 1s` |
| 3 | No buffering of the response: server-sent events reach the client as they are written | the default: no `option http-buffer-request`, no compression | `responseForwarding.flushInterval: -1ms` |
| 4 | Timeouts never shorter than the product's: reading a request, at least 40 s; a response and inactivity, at least 10 m 30 s | `timeout http-request 40s`, `timeout client 630s`, `timeout server 630s`, `timeout connect 5s` | entry point `respondingTimeouts` (`readTimeout: 40s`, `writeTimeout: 630s`, `idleTimeout: 630s`); servers transport `forwardingTimeouts` (`responseHeaderTimeout: 630s`, `dialTimeout: 5s`) |
| 5 | Retry on another instance only when the connection could not be opened; never resend a request that reached an instance | `retries 2`, `option redispatch`, `retry-on conn-failure` | the `retry` middleware, which reissues a request only when the backend could not be contacted |
| 6 | Drain: an instance that fails its check gets no new request, and the requests in flight are left to finish | the default for a server marked down | the same |
| 7 | The load balancer's own stop lets requests finish for the drain time | `hard-stop-after 45s`, the soft stop signal `SIGUSR1` | `lifeCycle.requestAcceptGraceTimeout: 5s`, `graceTimeOut: 45s` |
| 8 | The administration API on its own entry point and port, on an internal network only, with its own backend to the instances' administration listener (8081) | a second `frontend` and `backend` bound to the internal address | a second entry point and router |
| 9 | No session affinity of any kind | no `cookie`, no `stick-table` | no `sticky`, no `hrw` |
| 10 | Pass `X-Forwarded-For`; the client's `Authorization` and the body untouched; no access log of the query, headers or bodies | defaults, `option forwardfor`, `log-format` with `%HPO` | defaults, no access log |

**Why each one.**

The instances put no bound on the number of connections that a listener holds open: one that sends no request ends with the time for the headers or the idle time.
Set the bound in the load balancer (`maxconn` in HAProxy, in all and for each source where you can), and let the
processes open more files than that. The limits of Pandokos count requests that are authenticated, not connections.

1. **Fewest in flight.** A request here can last minutes. Round robin hands every third request to each instance
   whatever it is doing, and one instance ends up with all the long streams. Limits do not depend on the balance
   (they are shared), but memory, connections to providers and the drain time do.
2. **Active check on `/readyz`.** `/readyz` answers 503 when the instance cannot do its work: database away, a
   store unreachable under `limits.on_store_failure: refuse`, a clock more than 60 s from the counter store's, or
   after a termination signal. Checking `/healthz` (always 200 while the process lives) would keep sending traffic
   to an instance that cannot serve it. The check goes over TLS, to the listener the traffic goes to.
3. **No buffering.** A buffering load balancer holds a stream until it ends: the client sees nothing for minutes and
   the time to first token is the whole response. It also holds the memory.
4. **Timeouts.** The product's own limits decide when a request is too slow: `listeners.inference.read_header_timeout`
   plus `limits.request_body_read_timeout` (40 s with the defaults) to read a request, and `limits.max_request_duration`
   plus 30 s (10 m 30 s) to answer one. A load balancer that cuts earlier ends a request Pandokos would have
   finished, after the provider has already been charged for it. If you raise either key, raise the load
   balancer's.
5. **Retries.** A request whose connection could not be opened never reached an instance and can go to another. A
   request that reached an instance may have reached a provider: resending it would spend twice. Never retry on a
   status, never retry on a timeout of the response.
6. **Drain.** What makes a restart invisible: the instance answers `/readyz` 503 for `shutdown.readiness_delay`
   while still accepting, the load balancer's two checks notice, no new request goes there, and the requests in
   flight finish ([replicas guide, section 8](replicas.md#8-restarting-stopping-a-crashed-instance)). Set the delay
   above the load balancer's time to notice: 2 checks of 2 s here, so `5s`.
7. **The load balancer's own stop.** Stopping the load balancer must not cut the streams it carries: give it the drain
   time (45 s in the reference) and a stop grace above it.
8. **The administration API on its own entry point.** The administration listener holds the platform's controls and
   is not for the same audience as inference. Give it its own address on a network that only operators reach, and set
   `listeners.admin.trusted_proxies` to the network the load balancer reaches the instances from (with more than one
   proxy in a row, name every proxy in the chain), so that the source of a sign-in, which its throttle counts failures
   against ([sign-in guide](sign-in.md)), is the client's address and not a proxy's. (No audit row stores an address.)
9. **No affinity.** Pandokos holds no state that a second request needs from the same instance: every cache is
   refreshed from PostgreSQL, counters are shared, and a test sends consecutive requests of one client connection
   through the load balancer and sees more than one instance answer. Affinity would only make the balance worse and
   a drain slower.
10. **Forwarded headers and logs.** The client's address reaches the instance in `X-Forwarded-For` (believed only from
    `trusted_proxies`). The `Authorization` header carries the inference key and bodies carry prompts: an access log
    with headers or bodies on the load balancer is a leak of both. The query is content too: it carries the code and the state
    of a [consent](connections.md) and what a program asks an external API through a connection. Log the method and the path,
    not the query, the headers or the body.

## 2. The reference

```sh
cd deploy/compose/replicas
./setup.sh
docker compose -f compose.yaml -f compose.haproxy.yaml up -d --wait
docker compose -f compose.yaml -f compose.traefik.yaml up -d --wait     # the other one, not both
```

| | HAProxy | Traefik |
|---|---|---|
| Image | `haproxy:3.5.1-alpine`, pinned by digest | `traefik:v3.8.3`, pinned by digest |
| Files | `haproxy/haproxy.cfg` | `traefik/traefik.yaml` (static), `traefik/dynamic.yaml` |
| Balancing | `balance leastconn` | `strategy: p2c` |
| Providers of configuration | the file | the file provider only; no Docker socket, no dashboard, no API |
| Certificate | the installation's, from the secret files; the instances' certificate verified with the installation's authority | the same |
| Entry points | `:8080` published on `127.0.0.1:8080`; the administration entry point on `172.31.242.10:8081` | the same |

Each requirement number of the table is written beside the line of the configuration that meets it. The
networks: `edge` (the published inference entry point), `management` (internal: the administration entry point),
`backend` (internal: the load balancer to the instances). The load balancer is **not** on the `counters` or
`database` networks.

## 3. Traefik and `p2c`

Traefik has no least-connections strategy. Its strategies are `wrr` (weighted round robin, the default), `p2c`,
`hrw` and `leasttime`. The reference uses **`p2c`**, the power of two choices: Traefik draws two servers at random
and sends the request to the one with fewer active connections. With three instances it never picks the busiest one (the busiest loses every pair it is drawn in), but it does not
always pick the least loaded one either: the lightest wins every pair it is in, the middle one only against the
busiest. Under a long run of streams it therefore balances slightly worse than HAProxy's `leastconn`. `wrr` would pile streams as round robin does.
`leasttime` weighs the time to the first byte, which with models is the model's speed, not the instance's load, and
is not used.

That is a limit of the load balancer, not of Pandokos: limits, quotas and budgets are the same whichever instance
takes a request, because they are shared. The Compose test asserts only that every instance serves. If the balance
matters for your traffic, use HAProxy.

## 4. Behind TLS, and the entry points

- **TLS ends at the load balancer for clients and starts again to the instances**, which keep their listener
  certificates; the load balancer verifies them with the installation's authority and the instance's name. Do not
  run the hop in plaintext: the `Authorization` header and the prompts cross it.
- **The administration entry point** is on an internal network that nothing but operators reaches; it is not
  published. Reach it from a host on that network, or through a tunnel; the command line's `cli.server` points at it.
- **What not to enable.** Buffering of requests or responses, compression of event streams, session affinity or
  stickiness of any kind, retries of requests that reached an instance (a retry on a 5xx or on a timeout of the
  response), access logs that record the query, headers or bodies, a dashboard or an API of the load balancer on a published
  port, the Docker socket given to the load balancer.

### Passthrough, for certificate-bound tokens

A load balancer that **ends** TLS cannot carry a client certificate: the gateway would see the balancer's own
connection, and no header is read as a certificate. For callers whose tokens are bound to a certificate
([certificate-bound tokens guide](certificate-bound-tokens.md)) put a balancer in front that passes TLS through, layer 4 (TCP), or a proxy in
TCP mode that routes by the server name of the TLS hello and does not end TLS. The ten requirements hold, with two
restated: the health check uses the health listener (`/readyz` on 8082, no certificate is needed there), and the idle
and stream timeouts are the TCP layer's. The certificate a terminating proxy presents is the proxy's, never a caller's: no token is bound to it, and
no request that needs a certificate can pass through it. A platform that wants both runs two entry points
onto the same gateways, one that ends TLS and a passthrough entry on a second host; the reference edge in
`deploy/compose/bridge` has both frontends ([cells guide](cells.md#5-the-bridge)).

## 5. Checking a third load balancer

The Compose tests run these checks against both references (`go test -tags compose ./test/compose/ -run Replicas`,
which needs `PANDOKOS_TEST_IMAGE`; CI only). For another load balancer do each by hand, with three instances
behind it:

| Check | What to do | What to see |
|---|---|---|
| Reference (T-1207) | Bring it up; call `/readyz` and an inference route through it | Three healthy servers; a response; only loopback ports are published |
| Streaming (T-1208) | Stream a response from a slow provider, a fake that writes chunks with gaps | The first chunk arrives long before the last; a silent gap of 45 s does not end it; a client that leaves cancels the provider's request |
| Limits (T-1209) | A request-rate limit of R a minute; send more than R in a minute; a concurrency limit of C; hold C streams open | Exactly R admitted, then 429; the next request is refused with C open; every instance served requests; consecutive requests on one connection reach more than one instance |
| Health and drain (T-1210) | Kill an instance; stop another gracefully | The killed one gets no request after two failed checks and only its requests in flight fail; the stopped one fails none; started again it serves |
| Administration (T-1211) | Call the administration API through its entry point and through the inference one; sign in | It answers on its entry point only; that entry point is on the internal network only |
| Revocation (T-1212) | Revoke a key through the administration entry point; call with it through the inference one | Every instance refuses it within 2 s (normally under one second) |
| Secrets (T-1213) | Read the output of every container | No password, key or credential, the load balancer's included |

## 6. Where the load balancer sits in the failure behaviour

A load balancer that routes around an unready instance is what turns "a Pandokos instance lost its store" or "its
clock is wrong" into no failed request. When **every** instance is unready the load balancer answers, not
Pandokos: use its own error page. With `limits.on_store_failure: allow` instances stay ready while the store is away,
by design ([replicas guide, section 5](replicas.md#5-when-the-store-fails)).
