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
	"sync"
	"syscall"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/config"
	"github.com/Suthidakhr/ASK/backend-go/internal/httpapi"
	"github.com/Suthidakhr/ASK/backend-go/internal/jobs"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
	"github.com/Suthidakhr/ASK/backend-go/internal/pipeline"
	"github.com/Suthidakhr/ASK/backend-go/internal/scheduler"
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
// migrate (direct URL) → pool (pooled URL) → job queue + boot recovery →
// demo seed (dev only) → handler registry + lane runners → scheduler (load) →
// services + HTTP handler (the operator routes need the loaded scheduler) →
// listen → start the workers → start the scheduler loop →
// serve HTTP → shutdown sequence (stop the scheduler, stop claiming, grace,
// re-queue interrupted jobs, wait for the HTTP drain, close the pool).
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
	defer db.Close() // last: after the workers and the HTTP drain are done

	bootCtx := logx.NewContext(ctx, logger)
	q, err := jobs.NewQueue(db, clk, cfg.JobMaxDeferrals)
	if err != nil {
		return err
	}
	// Boot recovery (D-092, D-296) before any worker of this process can claim
	// (D-297): the previous process is gone, so its running rows are re-queued.
	// The DB being unreachable here fails the boot.
	if _, err := q.Recover(bootCtx, db); err != nil {
		return err
	}

	if cfg.SeedDemoData {
		// v1 computed its seed timestamps at start-up; so does v2 (D-176).
		if err := db.SeedDemo(ctx, clk.Now()); err != nil {
			return err
		}
		logger.Info("demo data seeded")
	}

	news := service.NewNews(db, clk, cfg.NewsRetentionDays)

	// Handlers by kind, registered before the runners start (D-299): a claimed
	// job of an unregistered kind is dead with "no handler registered".
	// Registered: housekeeping (Story 4.5), noop when SEED_DEMO_DATA=true
	// (4.7); still to come: ingest_news (5.3), analyze_article (6.4),
	// daily_brief and cluster_themes (7.1, 7.2).
	reg := jobs.NewRegistry()
	housekeeping := pipeline.NewHousekeeping(service.NewHousekeeping(db, clk))
	if err := reg.Register(jobs.KindHousekeeping, housekeeping.Handle); err != nil {
		return err
	}
	// The dev-only noop kind (operator walkthrough) is registered only with the
	// dev switch; in production a hand-inserted noop row dies unrun (D-086, D-366).
	if err := pipeline.RegisterNoop(reg, cfg.SeedDemoData); err != nil {
		return err
	}
	var runners []*jobs.Runner
	for _, rc := range []jobs.RunnerConfig{
		{Lane: jobs.LaneDefault, Workers: 1, Handler: reg.Handle, Grace: jobs.ShutdownGrace},
		{Lane: jobs.LaneAnalysis, Workers: cfg.AnalysisConcurrency, Handler: reg.Handle, Grace: jobs.ShutdownGrace},
	} {
		r, err := q.NewRunner(db, rc)
		if err != nil {
			return err
		}
		runners = append(runners, r)
		logger.Info("lane started", logx.KeyLane, string(rc.Lane), logx.KeyWorkers, rc.Workers)
	}

	// Scheduler (D-012). Each schedule is registered in the story that adds
	// its handler, because a job of an unregistered kind dies at once (D-316).
	// Registered: housekeeping (Story 4.5, D-340) — daily at 03:30 Bangkok, the
	// architecture's quiet slot with its own short Neon wake (D-044); a fresh
	// database runs it at the first boot (catch-up, D-318). Still to come:
	// ingest_news (5.3), daily_brief and cluster_themes (7.1, 7.2; AI-gated).
	// aiEnabled is false until Story 6.3a.
	sched, err := scheduler.New(db, q, clk, false)
	if err != nil {
		return err
	}
	housekeepingAt, err := scheduler.NewDailyAt(scheduler.TimeOfDay{Hour: 3, Minute: 30})
	if err != nil {
		return err
	}
	if err := sched.Register(scheduler.Entry{Name: "housekeeping", When: housekeepingAt, Job: jobs.Housekeeping}); err != nil {
		return err
	}
	if err := sched.Load(bootCtx); err != nil { // one query: the registered schedules' last slots
		return err
	}

	// After sched.Load: the operator services need the loaded scheduler
	// (POST /internal/tick runs its due-check; GET /internal/stats lists its
	// schedules). Nothing listens before net.Listen below.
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
		Tick: service.NewTicker(sched, q, db, clk, service.TickLimits{
			MaxJobs: cfg.TickMaxJobs,
			MaxWait: time.Duration(cfg.TickMaxSeconds) * time.Second,
		}),
		Stats: service.NewStats(db, clk, sched.Schedules()),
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

	// The workers' ctx keeps the root's values but not its cancellation: only
	// the shutdown sequence below stops them, so Story 4.4 can stop the
	// scheduler first (D-294). WithoutCancel ≈ copying the MDC to a thread
	// that is not interrupted with its parent.
	workCtx, stopClaiming := context.WithCancel(logx.NewContext(context.WithoutCancel(ctx), logger))
	defer stopClaiming()
	if ctx.Err() != nil {
		// A signal during boot: the runners start already stopped, so their
		// start drain claims nothing.
		stopClaiming()
	}
	var workers sync.WaitGroup
	for _, r := range runners {
		workers.Add(1)
		go func() {
			defer workers.Done()
			r.Run(workCtx)
		}()
	}
	// Redundant with each worker's start drain (D-277), harmless: the boot
	// sequence reads as the architecture states it.
	q.Notify(jobs.LaneDefault)
	q.Notify(jobs.LaneAnalysis)

	// The scheduler loop's ctx is derived like the workers' (D-322): only the
	// shutdown sequence stops it, before the workers.
	schedCtx, stopScheduler := context.WithCancel(logx.NewContext(context.WithoutCancel(ctx), logger))
	defer stopScheduler()
	schedDone := make(chan struct{})
	if cfg.SchedulerEnabled {
		if ctx.Err() != nil {
			stopScheduler() // signal during boot: Run returns without a due-check
		}
		logger.Info("scheduler started", logx.KeySchedules, sched.Len())
		go func() {
			defer close(schedDone)
			sched.Run(schedCtx)
		}()
	} else {
		close(schedDone)
		logger.Info("scheduler disabled", logx.KeySchedules, sched.Len())
	}

	httpDone := make(chan error, 1)
	go func() { httpDone <- httpapi.Serve(ctx, srv, ln, logger, httpapi.ShutdownTimeout) }()
	var httpErr error
	httpReturned := false
	select {
	case <-ctx.Done(): // SIGTERM/SIGINT: the HTTP server starts draining on its own
	case httpErr = <-httpDone:
		httpReturned = true
	}

	// Shutdown sequence (architecture "Graceful shutdown", D-294). Order matters.
	// (1) Stop the scheduler and wait for it, before the workers stop claiming
	//     (D-322): no slot is enqueued after the lanes stop. An in-flight slot
	//     write finishes: ≤ 5 s slotWriteTimeout for BEGIN + statements, plus
	//     ≤ 10 s for COMMIT/ROLLBACK, which WithTx runs on its own detached
	//     ctx (txEndTimeout) — ≈ 15 s worst case. Then refuse every later
	//     due-check, including one from POST /internal/tick still in flight in
	//     the HTTP drain (DW-82): no slot is enqueued after the lanes stop.
	stopScheduler()
	<-schedDone
	sched.Stop()
	if cfg.SchedulerEnabled {
		logger.Info("scheduler stopped")
	}
	// (2) Workers stop claiming; each lane marks itself stopped, so a waiting
	//     tick answers 503 at once, then gives running handlers
	//     jobs.ShutdownGrace, cancels them and re-queues their jobs as
	//     interrupted (D-093).
	stopClaiming()
	workers.Wait()
	logger.Info("workers stopped")
	// (3) The HTTP server has been draining concurrently (≤ ShutdownTimeout).
	if !httpReturned {
		httpErr = <-httpDone
	}
	return httpErr // (4) the deferred db.Close() runs last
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
