# End-to-end tests

Playwright drives the built app in Chromium against a real headscale and a real
Tailscale node, all in Docker.

## Run locally

You need Docker with Compose v2, `jq` and a built frontend in `dist/`. See
[docs/build.md](../docs/build.md); the `app-pkg` artifact of a CI run also works.
Node is not needed: Playwright runs in a container.

```sh
e2e/run.sh                 # all tests
e2e/run.sh tcp vnc         # some spec files
e2e/run.sh -g T7           # tests whose title matches
KEEP=1 e2e/run.sh          # leave the stack running afterwards
```

`run.sh` builds the images, starts the stack, creates a headscale user, a
reusable pre-auth key and an API key, runs the tests and tears everything down.
It writes the keys and your user ID to `e2e/.env`, because Compose reads it even
when the docker CLI does not see the shell's environment (a Flatpak shim, a
remote context). After `KEEP=1`, stop the stack with
`docker compose -f e2e/compose.yaml --profile test down --volumes`.

Output, all gitignored:

| Path | Content |
| --- | --- |
| `results/baseline.json` | B1 numbers |
| `results/t7-two-tabs.json` | T7 measurements |
| `results/compose.log` | Logs of every container, with timestamps |
| `playwright-report/`, `test-results/` | HTML report, and traces of failed tests |

## CI

The `e2e` job in `.github/workflows/ci.yaml` runs `e2e/run.sh` on the `app-pkg`
artifact. It uploads `results/` as `e2e-results` on every run, and the report
and traces as `e2e-report` when it fails. It is not a required check.

## The stack

| Service | Role |
| --- | --- |
| `caddy` | TLS for `https://headscale.test`: `/admin` goes to `guacscale`, the rest to `headscale` |
| `headscale` | headscale 0.29.6 with the embedded DERP server |
| `guacscale` | The image built from the repository's `Dockerfile` and `dist/` |
| `target` | `tailscale/tailscale` node `e2e-target`, with Tailscale SSH |
| `bench`, `vnc` | Fixtures in the target's network namespace: `fixtures/bench/main.go` (TCP source, sink, echo, and a VNC proxy that closes after 5 s) and an Xvnc with a magenta screen |
| `playwright` | Runs the tests on the same network |

Choices:

- **TLS from a local CA.** The browser client always dials DERP over
  `https`/`wss` (`derphttp` `urlString` in tailscale.com), unless
  `TS_DEBUG_USE_DERP_HTTP` is set, which a page cannot do. So plain http would
  register the node but carry no data. `certs.sh` makes a throwaway CA.
  Chromium trusts it through its NSS database (`playwright.sh`), and the target
  through `SSL_CERT_FILE`.
- **Not `ignoreHTTPSErrors`.** With it, Chromium still refuses to register the
  service worker ("An SSL certificate error occurred when fetching the
  script").
- **The CA goes in with this image's `certutil`.** A database written by a
  newer NSS (Alpine's) loses its trust flags when Chromium reads it here.
- **Same origin.** The app and headscale share `https://headscale.test`, as in
  [docs/deploy.md](../docs/deploy.md). So the app's default control URL is
  right and no `config.json` is needed. An `https` control URL always uses port
  443, so Playwright runs inside the compose network rather than on the host.
- **Login** uses the `?authkey=` URL parameter.
- **Server-side checks** go over HTTP, since the tests have no Docker access:
  - the REST API (`/api/v1/node`, the same data as `headscale nodes list`);
  - `/debug/batcher` on the metrics port, allowed by the debug key in
    `headscale/debugkey`.
- **The target uses userspace networking**, the image default. It forwards
  inbound tailnet connections to the fixtures, with no TUN device or
  capabilities needed.

## Tests

| ID | File | Checks |
| --- | --- | --- |
| T1 | `login.spec.ts` | Auth key login reaches Running; the machine list shows the target as connected with SSH |
| T2 | `ssh.spec.ts` | SSH through the terminal UI as root; a command's output shows in the terminal |
| T3 | `vnc.spec.ts` | VNC through the UI; the canvas shows the fixture's magenta screen |
| T5 | `tcp.spec.ts` | `window.ipn.tcp`: 8 MiB each way with sha256, 1000 echoed messages in order, 4 parallel streams each downloading and uploading 2 MiB |
| T6 | `vnc.spec.ts` | **Expected to fail.** The fixture closes a VNC connection; the UI should show the connect form again |
| T7 | `tabs.spec.ts` | Two tabs with the same identity hold 2 map sessions in headscale, then 1 after closing one |
| T8 | `reload.spec.ts` | After 2 reloads the node keeps its ID, hostname and given name, and no node is added |
| B1 | `bench.spec.ts` | Download and upload MB/s (median of 5 runs of 8 MiB) and 64-byte echo round trip p50/p95/p99 over `window.ipn.tcp`. Writes `results/baseline.json`; no thresholds |

T4 (RDP) is not covered yet: it needs an RDP server that works with IronRDP
0.9.1.

**T6, suspected bug B2.** On EOF, Go's `readLoop` returns without telling JS,
and `IpnRawTcpChannel` never fires `onclose`. So noVNC never learns that the
server closed the connection. The test goes through noVNC, because that is
where the channel's close is observable: `window.ipn.tcp` has no close
callback. Remove `test.fail()` once the close is propagated. Playwright reports
the test as failed if it starts passing.

**T7.** The signal is the session count per node from headscale's batcher. It
was 1, then 2, then 1 in every run so far. Expect 1 throughout once tabs share
one client. The test also records, for each 15 s window, headscale's
`mapresponse` counters and the first tab's log lines per minute. These are only
measurements: other nodes joining and leaving add noise.

## Known limits

- Chromium only.
- Nodes from earlier tests stay in headscale. Each test logs in with a fresh
  browser context, and so as a new node.
- `Running` comes before the DERP connection is up, so the first dial right
  after login can time out. `login()` retries an echo until the data path works.
- Writes in the tests are awaited one at a time. Overlapping writes on one
  connection can corrupt the stream (`jsTCPSession.write` in
  `package/tailscale/tailscale.go`); that belongs in a unit test,
  because here it only happens when a write blocks.
- B1 numbers depend on the machine and vary between runs, also locally. They
  are for comparing builds on the same machine.
- `@playwright/test` in `package.json` must stay at the version of the
  Playwright image in `compose.yaml`.
