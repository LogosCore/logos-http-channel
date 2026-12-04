# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What This Is

`logos-http-channel` is a Go module that implements HTTP transport for Logos minion communication. It receives HTTP requests (any method, any path) containing a binary payload, extracts the build id (16 raw bytes) and the minion's ciphertext, and forwards them to the Logos core sync endpoint: the ciphertext as the raw request body, the ids in `Logos-*` headers. Core's reply is packed back into the same binary format. It also distributes files: a GET with no body to the path of a distribution strategy core says it serves gets that strategy's file.

It ships only as a Docker image: a `v*` tag builds and publishes it (`.github/workflows/docker-image.yml`). Nothing imports it as a Go module; its module path is `github.com/logoscore/logos-http-channel/v3`, matching the tags' major version.

## Commands

```bash
go run ./cmd/http-channel --config .env    # run the server
go test ./...                               # run all tests
golangci-lint run ./...                     # lint, as CI runs it
go build -o http-channel ./cmd/http-channel # build binary
```

CI (`.github/workflows/ci.yml`, the same file in module-core, channel-core, factory-core and the HTTP, TCP and SSH modules; the protocol's adds 32-bit builds, Dumbo's and Raven's run their generated page and script) runs `go test ./...` and golangci-lint v2.13.2 with its default linters (no config file) on pushes to `main`, on `v*` tags and on pull requests. The code is kept at 0 issues: fix a finding (an explicit `_ =` with the reason, for a Close whose error says nothing) rather than excluding it.

## Architecture

**Binary wire format** (request and response):

```
[offset:1 byte][enc_part1:offset bytes][id:16 bytes raw UUIDv4][enc_part2:remaining bytes]
```

- `offset` — position where the 16-byte UUID is embedded within the encrypted payload (0–255)
- `id` — raw UUIDv4 bytes (16 bytes), formatted as a lowercase UUID string for core (`Logos-Build-Id`)
- `encrypted_data` — `enc_part1 + enc_part2` concatenated, sent to core as it is (the request body)
- Response uses a random offset so the UUID position varies per response

**Entrypoint:** `cmd/http-channel/main.go` — embeds `icon.svg` and `icon-light.svg` (the channel's icon in core's UI and the same drawing with heavier lines for light themes, sent at registration as `Icon` and `IconLight`; `TestIconIsValid` checks both against `protocol.ValidateIcon`), loads config, builds the handler and its management server, starts the client server, the internal health server and the control-plane session (`channel-core/v3/pkg/channel.Run`, which declares the minion connection schema from `internal/connection` and, through `Config.Distribution`, a channel-core `distribution.Distributor` of `internal/distribution`'s schema, whose `OnChange` hands its strategies to the handler, `SetStrategies`). On SIGINT/SIGTERM it drains the servers first, then deregisters.

**Internal packages:**

- `internal/config/` — environment-based config (`CHANNEL_ID`, `LISTEN_ADDR`, `LOGOS_CORE_BASE_URL`, `CORE_SYNC_TIMEOUT`, `HEALTH_LISTEN_ADDR`, `MAX_BODY_BYTES`, `LOG_FORMAT`, `RABBITMQ_*`, `SIMULATE_LATENCY`). The defaults reach logos-core's dev stack from the host (core at `localhost:8002`, RabbitMQ as `logos`); `RABBITMQ_PASSWORD` has none and is required. `.env.example` sets only the password: `docker compose` reads `.env` too, and a core URL or broker host set there would override the compose file's in-network ones.
- `internal/transport/http/httpserver/` — `Handler` is the client handler: bare (no ServeMux, so no redirects), treating every request as a message. It reads `RuntimeConfig` (max body) from an atomic pointer per request, so `SetConfig` applies live; `CoreConfig` (core's base URL, sync timeout) is fixed from env; keeps atomic counters (`Stats`) and a drain flag. `New` wraps it in the client server; `NewHealth` serves `GET /healthz` on a separate internal port. Contains binary pack/unpack logic and inline sync client.
- `internal/connection/` — the minion connection schema declared at registration (`module.Config.Connection`, version 4): what minions are given to reach the channel, per connection kind (`reverse-call`, `reverse-persistent`), each kind's fields in full even where they repeat (`ws_reconnect_backoff` is the WebSocket's alone; the timing fields' descriptions differ per kind). `mode` comes first: `url-based` (the default) or `factory-based`, where the factory decides the addresses; `base_url` and `extra_base_urls` apply only with `url-based`, through their `when` (docs: minion-connection, Fields that depend on another), which needs a protocol that takes `when` on connection fields. Every field has a `num`, its `Order`'s (1 `base_url` to 13 `ws_reconnect_backoff`) but `mode`'s (14, at order 0 to show first), the same in each kind: a minion built from a minion config reads its settings by it (docs: minion-connection, Field numbers), so a number stays its field's, a new field takes the next one and a removed field's is never given again; `TestFieldNumbers` pins them. No transport/method/path parameters — the channel accepts all of them.
- `internal/distribution/` — the params of the channel's file distribution strategies, declared at registration under `distribution` (docs: contracts/file-distribution): `path` (num 1, required, from `/`, no query/fragment/whitespace; the `summary`; a client names the download after its last part) `content_type` (num 3, format `media_type`, default `application/octet-stream`) and `headers` (num 4, `string_map`: key_pattern an HTTP token, value pattern no control character but tab, 1024 each, 32 at most); num 2 was `save_as`, retired (the test checks no field takes it). Numbers pinned by `TestFieldNumbers`, as the connection schema's.
- `internal/management/` — the management manifest (properties, `drain`/`resume`/`close_connections`/`check_core` actions, counter status) built from env config, bound to the `Handler` via `logos-golang-module-core/pkg/mgmt`. An action that would change nothing declares it in `available_when` (drain while draining, resume while not, closing WebSockets with none open). Settings for reaching core stay env-only; don't make them manageable.

Control-plane plumbing (reconnect, register/heartbeat/deregister, serving management on the `rpc_queue`) lives in module-core `pkg/module` (wrapped by channel-core `pkg/channel`); this repo only declares what is managed. Keep it that way: no lifecycle code here, no channel-specific behavior pushed into channel-core, and nothing channel-specific in module-core. Core rejects sync (403 → client 404) from unregistered instances.

**Request flow:**

1. Accept any method on any URL path (body capped at `MAX_BODY_BYTES`)
2. Parse binary body: extract offset, raw UUID, encrypted data parts
3. Build an `InboundMinionMessage` (formatted UUID string, the ciphertext as bytes)
4. POST it to `{LOGOS_CORE_BASE_URL}/api/channel/sync`: the ciphertext as an `application/octet-stream` body, `Logos-Message-Id` / `Logos-Build-Id` / `Logos-Channel-Instance` headers, and `Logos-Peer-Address`: the client's IP (`peerAddress`, from `clientIP`: the leftmost `X-Forwarded-For` address, else `X-Real-IP`, else the peer; every proxy is believed, whatever its address; a WebSocket's is the handshake's)
5. Read core's reply with channel-core's `syncclient.ReadReply`: 200 with ciphertext, or 204 with nothing for the minion (403 counts as rejected by core)
6. Pack response: random offset, split the reply's data, embed raw UUID
7. Return raw bytes (`application/octet-stream`)

**Logging:** `log/slog` only, built by module-core `logging.New` (`LOG_FORMAT` json/text on stderr, level from the `log_level` property via a `slog.LevelVar`, teed into `logstream.Hub` for core's live tail). Each request logs exactly one line when it ends (`httpserver/requestlog.go`): served at debug, client mistakes at info, core trouble at warn; all request headers unredacted, never the body or the minion payload fields.

**WebSocket** (`httpserver/websocket.go`): a valid handshake on any path opens a `reverse-persistent` connection whose binary frames are messages in the same packed format. At the first frame the channel opens a connection socket to core (channel-core `connclient`, `/api/channel/connection`) and carries frames both ways: the minion's to core, and core's (replies, and messages core starts) back packed like a response. When the socket to core closes (core restarted or closed it) or a send to core fails, the channel closes the minion's connection (`core_closed`, `relay_failed`): the minion reconnects and its first message ties a new socket to its session, so it need not check in on a schedule. Answered pings count as activity for `ws_idle_timeout`. The handshake is validated before `websocket.Accept` so a bad one still gets the plain 404; any failure on an open connection closes it with no reason. Connections are hijacked, so `ShutdownWebSockets` (not `http.Server.Shutdown`) closes them; drain closes them too.

**Simulated latency** (`httpserver/latency.go`, for testing): with `SIMULATE_LATENCY=true` the manifest declares `simulated_latency` (duration, `0s`) and `simulated_latency_jitter` (%, 0) and the `simulating_latency` status (an alert), and main builds the handler `WithSimulatedLatency()`; without it nothing is declared and nothing is ever delayed. `RuntimeConfig.Latency` delays every message each way: a plain request before it goes to core and its answer (a 404 too) before it is written; a WebSocket's handshake by a round trip, and each frame through a `delayLine` per direction (`lagIn`, `lagOut`), first in, first out, so order holds whatever the jitter and a burst is not spread out. A frame with no delay and none ahead of it goes straight on (the path without the option), and a close goes through the line behind the frames before it (`after` marks). The dev compose file sets it `true`.

**File distribution** (`httpserver/files.go`): `WithFiles` gives the handler the `Distributor` (as the `Files` interface: `Ask`, `Open`; tests fake `Ask`), `SetStrategies` the strategies core says the instance serves, indexed by `path` (an atomic map; several at one path asked in id order, the next on `not_found`; a strategy with no usable path logged, not served). `fileAt`: a GET with no body (`ContentLength == 0`, no `TransferEncoding`), not a WebSocket handshake, whose `URL.Path` is a strategy's exactly; every other request stays a minion's message (a minion's GET carries a body). `serveFile`: drain → 404; `Ask` within `CORE_SYNC_TIMEOUT`, for the request's `recipient` (the client's IP, `peerAddress`; details the request log line's fields, `clientAttrs` and `logging.Headers`, built by module-core's `logstream.Attrs` as the live tail builds them: core records it with the fetch) (a refusal → 404 `not_served`, info; another error → 404 `core_error`, warn); `Open` with the request's context, then 200 with the strategy's `content_type` (as `mime` writes it; none or not a media type: `application/octet-stream`, never the type core detected), the strategy's `headers` (`responseHeaders`: by canonical name, `ownHeaders` and names or values that are no header's left out and logged, as core still sends params that no longer fit), the file's length and `Cache-Control: no-store` (no `Content-Disposition` unless `headers` sets one: the client names the file after the path; a `save_as` param core still sends is ignored), streamed by `copyHeld`, which holds each chunk back until the next read succeeds, so a body that fails channel-core's size/SHA-256 check at its end never reaches the client whole. No ranges, no HEAD, no simulated latency: each GET is one download core counts. Counters in `FilesStats` (`distribution_strategies`, `downloads_total`, `downloads_failed_total`); file requests also count in `requests_total` and succeeded/failed.

**Every failure returns a plain `404 page not found`** (`http.NotFound`); the reason is only logged. Never return other error statuses to clients.

**External dependencies:** `logos-golang-protocol` — the sync call's types and headers (`InboundMinionMessage`, `OutboundMinionMessage`); `logos-golang-module-core` — control-plane session (`pkg/module`), management server (`pkg/mgmt`), logging and live log tail; `logos-golang-channel-core/v3` — `pkg/channel.Run` (module session as a channel, with the connection schema), `pkg/syncclient.ReadReply` (core's reply), `pkg/connclient` (connection sockets for WebSockets) and `pkg/distribution` (the strategies core says it serves, `distribution.fetch` and the checked download).

## Testing

Tests are integration-style with a built-in core simulator (`test_logos_core_test.go`) that stubs `/api/channel/sync`. The mock reads the raw-body request (`readSync`), prepends `resp:` to the data and answers with it (`writeSync`).
