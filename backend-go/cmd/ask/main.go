// Command ask runs the ASK v2 API and background workers.
//
//	ask                  migrate (if MIGRATE_ON_START) and serve HTTP
//	ask migrate up       apply pending migrations, then exit
//	ask migrate status   list migrations and the database version, then exit
package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/config"
	"github.com/Suthidakhr/ASK/backend-go/internal/httpapi"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
	"github.com/Suthidakhr/ASK/backend-go/internal/service"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

const usage = "usage: ask [migrate up|migrate status]"

type command int

const (
	cmdServe command = iota
	cmdMigrateUp
	cmdMigrateStatus
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// After the first signal, restore default handling so a second Ctrl-C/SIGTERM
	// force-quits during the up-to-20 s drain.
	context.AfterFunc(ctx, stop)
	err := run(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		logx.New(os.Stdout, slog.LevelInfo).Error("service failed", logx.KeyErr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	cmd, err := parseArgs(args)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := logx.New(stdout, cfg.LogLevel)

	switch cmd {
	case cmdMigrateUp:
		return migrateUp(ctx, cfg, logger)
	case cmdMigrateStatus:
		return migrateStatus(ctx, cfg, logger)
	default:
		return serve(ctx, cfg, logger)
	}
}

func parseArgs(args []string) (command, error) {
	switch {
	case len(args) == 0:
		return cmdServe, nil
	case len(args) == 2 && args[0] == "migrate" && args[1] == "up":
		return cmdMigrateUp, nil
	case len(args) == 2 && args[0] == "migrate" && args[1] == "status":
		return cmdMigrateStatus, nil
	default:
		return 0, errors.New(usage)
	}
}

// serve wires the service in the architecture's order: config → logger →
// migrate (direct URL) → pool (pooled URL) → demo seed (dev only) → services → HTTP.
func serve(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	clk := clock.System{}
	logger.Info("service configured",
		logx.KeyPort, cfg.Port,
		logx.KeyLogLevel, strings.ToLower(cfg.LogLevel.String()),
	)

	if cfg.MigrateOnStart {
		if err := migrateUp(ctx, cfg, logger); err != nil {
			return err
		}
	} else {
		logger.Info("migrations skipped")
	}

	// Opened only after migrations; it does not connect until the first query.
	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close() // after Serve has drained the HTTP requests

	if cfg.SeedDemoData {
		// v1 computed its seed timestamps at start-up; so does v2 (D-176).
		if err := db.SeedDemo(ctx, clk.Now()); err != nil {
			return err
		}
		logger.Info("demo data seeded")
	}

	news := service.NewNews(db, clk, cfg.NewsRetentionDays)
	deps := httpapi.Deps{
		Ready:  db,
		News:   news,
		Ingest: news,
		Attach: news,
		Brief:  service.NewBrief(db, clk),
		Themes: service.NewThemes(db, clk),
		Market: service.NewMarket(db, clk),
		// The legacy /market/overview, /ticker, /indices mock data is demo data:
		// only with the demo seed (D-112 ⏳ OWNER default, D-025).
		LegacyMarket: cfg.SeedDemoData,
		Machine: httpapi.MachineAuth{
			WebhookToken:       cfg.WebhookToken,
			InternalToken:      cfg.InternalToken,
			TrustedProxyHeader: cfg.TrustedProxyHeader,
		},
	}
	srv := httpapi.NewServer(httpapi.NewHandler(logger, cfg.AllowedOrigins, deps), logger)
	ln, err := net.Listen("tcp", net.JoinHostPort("", strconv.Itoa(cfg.Port)))
	if err != nil {
		return err // already reads "listen tcp :8000: bind: address already in use"
	}
	logger.Info("http server started", logx.KeyAddr, ln.Addr().String())

	return httpapi.Serve(ctx, srv, ln, logger, httpapi.ShutdownTimeout)
}

func migrateUp(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	m, err := store.NewMigrator(cfg.DatabaseURLDirect)
	if err != nil {
		return err
	}
	defer func() { _ = m.Close() }()

	applied, version, err := m.Up(ctx)
	if err != nil {
		return err
	}
	logger.Info("migrations applied", logx.KeyApplied, applied, logx.KeyDBVersion, version)
	return nil
}

func migrateStatus(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	m, err := store.NewMigrator(cfg.DatabaseURLDirect)
	if err != nil {
		return err
	}
	defer func() { _ = m.Close() }()

	states, version, err := m.Status(ctx)
	if err != nil {
		return err
	}
	pending := 0
	for _, s := range states {
		state := "applied"
		if !s.Applied {
			state = "pending"
			pending++
		}
		logger.Info("migration", logx.KeyMigration, s.Name, logx.KeyState, state)
	}
	logger.Info("migration status", logx.KeyDBVersion, version, logx.KeyPending, pending)
	return nil
}
