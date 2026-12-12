# Changelog

From v3.7.3 on, releases that only take new tags of `logos-golang-protocol`,
`logos-golang-module-core` and `logos-golang-channel-core` (v3.7.3 to
v3.7.17 bar v3.7.15, v3.8.2 to v3.8.25 bar v3.8.5 and v3.8.7, v3.9.2, v3.10.2, v3.14.1, v3.17.1, v3.17.2, v3.18.1, v3.18.3, v3.18.4) are not
listed: their tags say which.

## v3.18.2

- **Fixed: core refused every minion message.** The sync request the
  channel builds itself carried no link secret, so core answered 403 (the
  minion saw 404) to every check-in since v3.18.0; channel-core's clients
  (WebSockets, file distribution) were not affected.

## v3.18.0

- **Core's broker over TLS.** `RABBITMQ_TLS=true`: AMQP over TLS to core's
  front (5671 by default) from another host, trusting its certificate as
  the `LOGOS_CORE_*` settings say (module-core's `module.BrokerURL`).
- Every request to core carries the instance's link secret (channel-core
  v3.12.0).
## v3.17.0

- **Downloads go with no name.** The distribution param `save_as` is gone
  (its number, 2, retired), and so is the `Content-Disposition` header: a
  client names a download after the path's last part, so a strategy's
  `path` ends with the name the file should have (`/updates/setup.exe`),
  and a browser shows a type it can (a PDF, an image) rather than saving
  it. A strategy that still has a `save_as` is served as before, the param
  ignored; core shows it as a param the channel no longer declares.
- **Response headers.** A new distribution param, `headers` (number 4, a
  `string_map`): headers a strategy's downloads go with, by name, one value
  each, up to 32 (a name an HTTP token, a value up to 1024 characters with
  no control character but tab, so core refuses a line break). The
  channel's own stay as they are: `Content-Type` (the `content_type`
  param), `Content-Length`, `Content-Encoding`, `Cache-Control: no-store`
  and the hop-by-hop headers are left out, logged.

## v3.16.0

- **File distribution.** The channel declares the params of the
  distribution strategies that name it (`distribution`: `path`, required,
  `save_as`, and `content_type`, default `application/octet-stream`, in the
  protocol's `media_type` format, so core's web app suggests types as it is
  typed), holds those core says it serves (`distribution.sync`,
  `distribution.update`), and serves each one's file at its path: a `GET`
  with no body there asks core for it (`distribution.fetch`, one download
  taken) and streams it from core's link, checked against the file's size
  and SHA-256 (the last chunk held back until it is). Any failure is the
  plain 404, a refusal included. Every other request to that path is a
  minion's message, as before. Each fetch says who the file is for (the
  client's IP address; the fields of the request's log line, headers
  nested), which core records with its outcome. New status values: `distribution_strategies`,
  `downloads_total`, `downloads_failed_total`. It takes
  `logos-golang-channel-core` v3.11.0, `logos-golang-module-core` v0.4.0
  (`logstream.Attrs`) and the protocol v0.72.0 (the `media_type` format,
  the fetch's recipient).

## v3.15.0

- **What tells its connections apart.** Each kind's schema names `mode`
  and `base_url` as its `summary`: core's web app shows a connection by
  its kind and those (`url-based · https://edge.example.com`, or
  `factory-based` alone) wherever it lists one, `switch_connection`'s
  choices among them. Display alone: the schema stays version 4, and
  minions read nothing new. It takes the protocol's `summary` (v0.70.0).

## v3.14.0

- **Mode: url-based or factory-based.** Each kind's settings start with
  `mode`: `url-based`, the default, as before; or `factory-based`, where
  the factory decides the minion's addresses when it builds it. `base_url`
  and `extra_base_urls` apply only with `url-based` (their `when`): core's
  forms show them only then, core refuses them otherwise, and a
  factory-based connection gives a minion neither. The connection schema
  is version 4: a factory builds through the channel once it lists 4. It
  takes the protocol's `when` on connection fields (v0.67.0).

## v3.13.1

- **A longer delay line.** With simulated latency, a WebSocket's delay line
  holds 1024 frames each way, up from 64. A minion that keeps many messages
  waiting over a slow round trip (one every 5 ms for 0.8 s is 160) was held
  back by the line, not by the link it plays. Only with `SIMULATE_LATENCY`.

## v3.13.0

- **Simulated latency, for testing.** With `SIMULATE_LATENCY=true` the
  channel declares `simulated_latency` (default `0s`) and
  `simulated_latency_jitter` (default `0` %), which core sets live: every
  message waits the latency each way, through requests and WebSockets
  alike, so a round trip takes twice it longer, and a WebSocket's frames
  keep their order. The `simulating_latency` status flags it while set.
  The dev compose file sets `SIMULATE_LATENCY=true`.

## v3.12.0

- **Every proxy in front is believed; `TRUSTED_PROXIES` is gone.** The
  client's address (`client_ip`, and core's `Logos-Peer-Address`, the
  session's external address) is the leftmost address in
  `X-Forwarded-For`, else `X-Real-IP`, else the peer, whatever the peer's
  address. Before, those headers counted only from a peer listed in
  `TRUSTED_PROXIES`, empty by default: behind nginx on a Docker host every
  session showed the bridge's gateway (172.18.0.1). A client that reaches
  the channel directly can now name any address in those headers.

## v3.11.0

- **`LOGOS_CORE_BASE_URL`, not `LOGOS_SYNC_BASE_URL`.** Core's base URL
  takes the name the other modules give it. The old name is not read: a
  deployment that still sets it gets the default, `http://localhost:8002`,
  so rename it. The value must be `http(s)://host[:port]` (a trailing
  slash is dropped), or the channel does not start.

## v3.10.3

- **Registers again after core or its RabbitMQ was away.** With
  `logos-golang-module-core` v0.3.5 (through `logos-golang-channel-core`
  v3.9.5). A register sent while the broker had no queue for core (RabbitMQ's
  container recreated, as `docker compose down/up` does, and core not started
  on it yet) was dropped, and the channel waited for its reply for good: core
  kept it dead and refused its minions' messages (the plain 404) until the
  channel was restarted. Every call to core now has a deadline, a request no
  queue takes comes back at once and is sent again every 5 s, so the channel
  registers within seconds of core.

## v3.10.1

- **Broker defaults fit core's dev stack.** `RABBITMQ_USER` defaults to
  `logos` (logos-core's `RABBITMQ_DEFAULT_USER`), and `RABBITMQ_PASSWORD`
  has no default: the channel does not start without it. `guest` never
  worked with core's broker. `.env.example` sets only the password, since
  `docker compose` reads `.env` too.
- Requires `logos-golang-module-core` v0.3.3 and `logos-golang-channel-core`
  v3.9.3 (`logos-golang-protocol` still v0.50.0: v3.10.2 takes v0.55.0).

## v3.10.0

- **Numbered fields.** Every field of the connection schema has a number,
  its order's (`base_url` 1 to `ws_reconnect_backoff` 13), the same in both
  kinds: a minion built from a minion config reads its settings by them
  (protocol v0.50.0 requires them). `TestFieldNumbers` pins them.

## v3.9.1

- Images: arm64 cross-compiled on the runner, not emulated (about twenty
  seconds instead of two minutes).

## v3.9.0

- **Core over HTTPS with a self-signed certificate**: `LOGOS_CORE_CA_FILE`,
  `LOGOS_CORE_CERT_SHA256` or `LOGOS_CORE_TLS_INSECURE` (module-core's
  `coretls`, for the sync calls and the connection sockets); a setting that
  does not read stops the channel at start.

## v3.8.7

- **Module path `github.com/logoscore/logos-http-channel/v3`**, as Go
  requires of v2+ tags: without it the Go proxy refused every v3 tag.

## v3.8.5

- The icon's lines are thinner, in step with BOB's and Dumbo's.

## v3.8.1

- golangci-lint at 0 issues, and a CI workflow runs the tests and the lint on
  pushes, tags and pull requests (only the image was built before, on tags).

## v3.8.0

- **WebSockets are `reverse-persistent` connections**, carried over a
  connection socket to core (channel-core's `connclient`) instead of a sync
  call per frame: core's replies and the messages it starts (tasks pushed,
  cancels) come back as they come. When core's socket closes, or a send to
  it fails, the channel closes the minion's connection: the minion
  reconnects and its first message ties a new socket to its session, so it
  need not check in on a schedule. `ws_max_inflight` is gone.
- **Connection schema v3**: `reverse-call` and `reverse-persistent` each
  declare their fields in full, described for the kind;
  `ws_reconnect_backoff` is the WebSocket's alone.

## v3.7.15

- MIT license, as the other Logos repositories.

## v3.7.2

- Dependencies: `logos-golang-protocol` v0.10.0, `logos-golang-module-core` v0.2.4, `logos-golang-channel-core` v3.2.4. No change in behavior.

## v3.7.1

- Dependencies: `logos-golang-protocol` v0.9.0, `logos-golang-module-core` v0.2.3, `logos-golang-channel-core` v3.2.2. No change in behavior.

## v3.7.0

- **The client's address goes to core** as `Logos-Peer-Address` with every message: the peer, or the client a proxy in `TRUSTED_PROXIES` forwarded for (a WebSocket's, its handshake's). Core keeps it as the session's external address.
- **Core refusing a message is the client's doing**: a `422` (the message does not open) or `409` (a replay) from core is logged at info as `refused`, not counted as a core error. The client gets the same 404 as for any failure.
- Needs `logos-golang-protocol` v0.8.0, `logos-golang-module-core` v0.2.2 and `logos-golang-channel-core` v3.2.1.

## v3.6.0

- **The minion id is now the build id**: the channel passes it to core as `Logos-Build-Id`. The minion wire format is unchanged. Needs a core that reads `Logos-Build-Id`, `logos-golang-protocol` v0.7.0, `logos-golang-module-core` v0.2.1 and `logos-golang-channel-core` v3.2.0.

## v3.5.0

- **Raw-body sync with core.** The minion's ciphertext goes to core as the
  request body (`application/octet-stream`), byte for byte, with
  `Logos-Message-Id`, `Logos-Minion-Id` and `Logos-Channel-Instance` headers,
  instead of base64 in a JSON envelope; core's reply is read the same way
  (200 with ciphertext, 204 with nothing for the minion). A third less on the
  wire to core and no base64 or JSON copies of the payload. The `check_core`
  action probes with an empty sync request. Needs a core that speaks the
  raw-body sync, `logos-golang-protocol` v0.6.0 and channel-core's
  `syncclient.ReadReply`.
- Registers with a description, shown on core's Modules page: "HTTP
  transport: relays minion messages to core over plain requests and
  WebSocket".
- Registers with an icon, shown in core's UI instead of the default channel
  icon: a browser window in front of a globe, and a request and its
  response, as line art (`cmd/http-channel/icon.svg`, embedded in the
  binary). `icon-light.svg` is the same drawing with heavier lines, sent as
  the icon for light themes (`Identity.IconLight`, module-core v0.2.0).
- Minion connection schema: optional `extra_base_urls`, more addresses of the
  channel in the base URL's form (up to 16), which a minion falls back to in
  order when the base URL cannot be reached. Still version 2: an optional
  field does not change what minions built for it read.
- Actions are available only when they change something: `drain` while not
  draining, `resume` while draining, `close_connections` while a WebSocket is
  open (`available_when`). Core greys out the others with the reason, and the
  channel refuses them with `action_unavailable`. Needs
  `logos-golang-protocol` v0.6.0 and `logos-golang-module-core` v0.2.0.
- Connection and request ids (`conn_id`, `request_id` in the logs, the message
  id and `X-Request-Id` sent to core) are UUIDv4 (`protocol.NewID`), the one
  id format across Logos, instead of ULIDs.

## v3.4.2

- `LISTEN_ADDR` and `HEALTH_LISTEN_ADDR` accept a bare port (`8080` means
  `:8080`, all interfaces). Any other value that is not `host:port` fails at
  config load with the variable named, instead of when the server listens.
- Both ports are bound before `logos-http-channel listening` is logged and
  before registering with core. A port that cannot be bound exits with an
  `ERROR` line (`listen failed`).
- Fatal errors after logging is set up (listen, serve, control plane) are
  logged at `ERROR`. Before, they went through `log.Fatal`, which slog
  printed at `INFO`.

## v3.4.1

- Dependency bump: `logos-golang-channel-core` v3.0.1,
  `logos-golang-module-core` v0.1.2, `logos-golang-protocol` v0.5.0. No
  behaviour change.

## v3.4.0

- **SDK split.** Builds on `logos-golang-module-core` v0.1.0 (control plane,
  management, logging) and `logos-golang-channel-core` v3.0.0
  (`channel.Run` with the connection schema), replacing channel-core v2.
  Management replies now carry the instance in their source. Otherwise the
  wire behaviour is unchanged.

## v3.3.0

- **Minion connection schema.** The channel declares at registration what
  minions are given to reach it (`internal/connection`, schema version 2):
  `base_url` (scheme, host and optional port; no path), `host_header`, `sni`,
  `proxy`, `tls_verify` (default off), `tls_pin_sha256`, `user_agent`,
  `headers` (a name → value map), `request_timeout`,
  `checkin_interval`, `checkin_jitter`, `ws_reconnect_backoff`.
- **`too_large`.** A request body or WebSocket message over `max_body_bytes`
  now logs at warn with outcome `too_large` (was `bad_request` at info) and
  counts in the new `too_large_total` status value.

## v3.2.0

- **WebSocket.** Minions may keep a WebSocket open (valid handshake on any
  path, alongside plain requests): each binary frame is one packed message,
  answered by one packed frame. Up to `ws_max_inflight` messages per
  connection in flight; the same minion UUID is answered in order. Failures
  close the connection without a reason; refused handshakes get the plain 404.
  New live properties `ws_max_connections`, `ws_max_inflight`,
  `ws_ping_interval`, `ws_idle_timeout`; status values for connections and
  messages; action `close_connections`. Drain and shutdown close connections
  gently (going away after in-flight messages). One log line per connection
  and per relayed frame.

- **Module management.** The channel declares a management manifest at
  registration and serves core's management RPC on its `rpc_queue`
  (`logos.channel.rpc.<CHANNEL_ID>`, consumed before registering):
  - Live properties `max_body_bytes`, `log_level`. Defaults are the env values.
    How the channel reaches core (sync URL, timeout) is env-only.
  - Actions `drain` (404 for every request; the heartbeat stays `healthy` and
    the `draining` status value shows the pause),
    `resume`, `check_core` (reachability and latency of the core sync URL).
  - Status counters `requests_total`, `succeeded_total`, `failed_total`,
    `core_errors_total`, `rejected_by_core_total`, plus `last_core_error`,
    `last_core_error_at`, `draining`; also sent in heartbeat metrics.
- The control-plane session (connect, serve management, register, heartbeat,
  deregister, reconnect with backoff) now runs on channel-core `pkg/module`;
  `internal/registration` is gone.
- **Live logs.** Logging moved to `log/slog`; core can tail it from the
  module's Logs tab (`logs` capability, channel-core `pkg/logstream`).
- **Request log:** one line per request with request id (sent to core as
  `X-Request-Id`), client address (`client_ip` honours `X-Forwarded-For` /
  `X-Real-IP` only from `TRUSTED_PROXIES`), method, path, query, sizes, all
  headers, core status and timing, status, duration and outcome. Served
  requests stay at debug.
- New `LOG_FORMAT` env: `json` (default) or `text`.
- `MAX_BODY_BYTES` is capped at 1 GiB. Shutdown drains for
  `CORE_SYNC_TIMEOUT` + 5s; compose sets `stop_grace_period: 40s`.
- New `CORE_SYNC_TIMEOUT` env (default `30s`): a per-request context timeout
  for core's sync reply, replacing the fixed HTTP client timeout.
- `log_level` is `debug` / `info` / `warn` / `error` (default `info`):
  `debug` adds every request outcome, `warn` keeps only core problems.

## v3.1.0

- Registers with core over RabbitMQ (`module.register` / heartbeat /
  `module.deregister`) using `logos-golang-channel-core/v2` `pkg/lifecycle`, so
  core's registration gate accepts this channel's sync traffic. Reconnects with
  backoff when RabbitMQ or core is unavailable; deregisters on shutdown after
  draining in-flight requests.
- New config: `RABBITMQ_HOST`, `RABBITMQ_PORT`, `RABBITMQ_USER`,
  `RABBITMQ_PASSWORD`, `RABBITMQ_VHOST`. `CHANNEL_ID` is the registration instance id.
- Default `LOGOS_SYNC_BASE_URL` is now `http://localhost:8002` (core's port).
- Image build version is reported to core at registration.
- Fixed: the `linux/arm64` image contained an amd64 binary.

## v3.0.0

Breaking:

- Any HTTP method is accepted as a minion message, not only POST.
- Every failure returns a plain `404 page not found` (previously 400/405/413/500/502).
- `/healthz` moved to a separate internal server (`HEALTH_LISTEN_ADDR`, default `:8081`).
  On the client port, `/healthz` is handled as a normal message path.

Added:

- `MAX_BODY_BYTES` (default 1 MiB) configures the request body cap.
  The core reply limit scales with it.

## v2.0.0

Breaking: the wire format and runtime model are replaced.

- Replaced profile-driven field extraction with a binary wire format:
  `[offset:1][enc_part1:offset][id:16 raw UUIDv4][enc_part2:rest]`.
  Responses use the same format with a randomized offset.
- Accepts POST on any path and forwards to `{LOGOS_SYNC_BASE_URL}/api/channel/sync`.
- Dropped the `logos-golang-channel-core` dependency and the profiles directory
  (`PROFILES_DIR` is no longer read).
- Switched to `logos-golang-protocol@v0.2.1` minion message types.
- Added `GET /healthz`.
- Request bodies are capped at 1 MiB (413 when exceeded).
- Request failures are logged.
- Graceful shutdown on SIGINT/SIGTERM.

## v0.3.0

- Implemented real profile-driven HTTP field extraction from:
  - `body:<field>`
  - `header:<name>`
  - `query:<name>`
  - `cookie:<name>`
- Added hint detection across transport locations.
- Fixed mapping flow to use resolved profile keys end-to-end.
- Added integration tests for hint/fallback/ambiguous and query+header mapping.
- Upgraded dependency to `logos-golang-channel-core@v0.3.0`.

## v0.2.0

- Added profile-driven runtime integration:
  - matcher resolve + `HandleWithProfile(...)`
- Added initial integration tests and mapping fixes.

## v0.1.0

- Initial HTTP channel scaffold with `/healthz` and `/sync`.
- Canonical `id` + `encrypted_data` flow wired to channel-core.
