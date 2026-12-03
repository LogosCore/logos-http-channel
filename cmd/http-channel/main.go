package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/logoscore/logos-golang-channel-core/v3/pkg/channel"
	chdistribution "github.com/logoscore/logos-golang-channel-core/v3/pkg/distribution"
	"github.com/logoscore/logos-golang-module-core/pkg/coretls"
	"github.com/logoscore/logos-golang-module-core/pkg/lifecycle"
	"github.com/logoscore/logos-golang-module-core/pkg/logging"
	"github.com/logoscore/logos-golang-module-core/pkg/logstream"
	"github.com/logoscore/logos-golang-module-core/pkg/module"
	"github.com/logoscore/logos-http-channel/v3/internal/config"
	"github.com/logoscore/logos-http-channel/v3/internal/connection"
	"github.com/logoscore/logos-http-channel/v3/internal/distribution"
	"github.com/logoscore/logos-http-channel/v3/internal/management"
	httpserver "github.com/logoscore/logos-http-channel/v3/internal/transport/http/httpserver"
)

// version is the module build version reported at registration; set with
// -ldflags "-X main.version=...".
var version = "dev"

// icon is the channel's icon in core's UI, sent at registration: a browser
// window in front of a globe, and a request and its response. Line art, so
// it reads the same light or dark; iconLight is the same drawing with
// heavier lines for light themes, as light lines on a dark background look
// heavier than dark ones on a light one.
//
//go:embed icon.svg
var icon string

//go:embed icon-light.svg
var iconLight string

func main() {
	var envFile string
	flag.StringVar(&envFile, "config", ".env", "path to .env fallback file")
	flag.Parse()

	cfg, err := config.LoadFromEnv(envFile)
	if err != nil {
		log.Fatalf("config load failed: %v", err)
	}

	// Logs go to stderr (LOG_FORMAT) at the managed log_level, and to core's
	// live log tail (which can ask for debug on its own) through the hub.
	var level slog.LevelVar
	logs := logstream.New(cfg.ChannelID)
	logger, err := logging.New(cfg.LogFormat, os.Stderr, &level, logs)
	if err != nil {
		log.Fatalf("logging: %v", err)
	}
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// How the channel trusts core's certificate (LOGOS_CORE_CA_FILE,
	// LOGOS_CORE_CERT_SHA256, LOGOS_CORE_TLS_INSECURE): a setting that does
	// not read stops it here, not at every request.
	if _, err := coretls.Client(); err != nil {
		log.Fatalf("core TLS: %v", err)
	}
	var opts []httpserver.Option
	if cfg.SimulateLatency {
		// For testing: core can slow every message (simulated_latency).
		opts = append(opts, httpserver.WithSimulatedLatency())
		slog.Warn("SIMULATE_LATENCY is set: core can slow every message the channel carries (simulated_latency, 0s until set)")
	}
	// File distribution: core tells the instance which strategies it serves
	// (distribution.sync and .update, served on its rpc_queue), and the
	// handler serves each one's file at its path (files.go). The handler is
	// made below; the distributor tells it every change.
	var handler *httpserver.Handler
	var files *chdistribution.Distributor
	files, err = chdistribution.New(distribution.Schema(), chdistribution.Options{
		CoreURL: cfg.CoreBaseURL,
		OnChange: func(chdistribution.Change) {
			handler.SetStrategies(files.Strategies())
		},
	})
	if err != nil {
		log.Fatalf("distribution: %v", err)
	}
	opts = append(opts, httpserver.WithFiles(files))
	handler = httpserver.NewHandler(cfg.ChannelID, httpserver.CoreConfig{
		BaseURL:     cfg.CoreBaseURL,
		SyncTimeout: cfg.CoreSyncTimeout,
	}, httpserver.RuntimeConfig{
		MaxBodyBytes: cfg.MaxBodyBytes,
	}, opts...)
	srv := httpserver.New(cfg.Listen, handler)
	// Without management (e.g. an env value the manifest rejects) the channel
	// still serves and registers; core just cannot manage it.
	mgmtSrv, err := management.New(cfg, handler, &level)
	if err != nil {
		slog.Warn("management disabled", "err", err)
	}
	health := httpserver.NewHealth(cfg.HealthListen)
	// Listen before saying so: a port that cannot be bound fails here, at
	// error level, before anything registers with core.
	for _, s := range []*http.Server{srv, health} {
		ln, err := net.Listen("tcp", s.Addr)
		if err != nil {
			fatal("listen failed", "addr", s.Addr, "err", err)
		}
		go func() {
			if err := s.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				fatal("server failed", "addr", s.Addr, "err", err)
			}
		}()
	}
	slog.Info("logos-http-channel listening", "addr", srv.Addr, "health", health.Addr, "channel_id", cfg.ChannelID,
		"core", cfg.CoreBaseURL, "core_sync_timeout", cfg.CoreSyncTimeout, "max_body_bytes", cfg.MaxBodyBytes,
		"log_format", cfg.LogFormat)

	// The control-plane session outlives ctx: in-flight requests must drain
	// while core still treats this instance as registered, so it is stopped
	// after the servers.
	regCtx, stopReg := context.WithCancel(context.Background())
	regDone := make(chan struct{})
	go func() {
		defer close(regDone)
		connSchema := connection.Schema()
		mc := channel.Config{
			Config: module.Config{
				AMQPURL: cfg.RabbitMQURL,
				Identity: lifecycle.Identity{
					ModuleType:  channel.ModuleType,
					ModuleName:  "http",
					Instance:    cfg.ChannelID,
					Version:     version,
					Description: "HTTP transport: relays minion messages to core over plain requests and WebSocket, and serves distributed files at their paths",
					Icon:        icon,
					IconLight:   iconLight,
				},
			},
			Connection:   &connSchema,
			Distribution: files,
		}
		// The live log tail is served on the management queue.
		if mgmtSrv != nil {
			mc.Management, mc.Logs = mgmtSrv, logs
		}
		err := channel.Run(regCtx, mc)
		if err != nil {
			fatal("control plane failed", "err", err)
		}
	}()

	<-ctx.Done()
	slog.Info("shutting down")
	// Long enough for a request waiting on core to finish; keep the
	// container's stop grace period above it (docker-compose.yml).
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.CoreSyncTimeout+5*time.Second)
	defer cancel()
	for _, s := range []*http.Server{srv, health} {
		if err := s.Shutdown(shutdownCtx); err != nil {
			slog.Warn("shutdown", "addr", s.Addr, "err", err)
		}
	}
	// WebSockets are hijacked connections Shutdown does not wait for: close
	// them after their in-flight messages, still registered with core.
	if err := handler.ShutdownWebSockets(shutdownCtx); err != nil {
		slog.Warn("shutdown websockets", "err", err)
	}
	stopReg()
	<-regDone
}

// fatal logs at error level and exits. log.Fatal would go through slog's
// default handler at info level once slog.SetDefault has run.
func fatal(msg string, args ...any) {
	slog.Error(msg, args...)
	os.Exit(1)
}
