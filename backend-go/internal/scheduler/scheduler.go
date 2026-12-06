package scheduler

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/jobs"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// Store is what the scheduler needs from the database; *store.Store implements it.
type Store interface {
	ListScheduleRuns(ctx context.Context) ([]store.ScheduleRun, error)
	WithTx(ctx context.Context, fn func(tx store.Tx) error) error
	UpsertScheduleRun(ctx context.Context, tx store.Tx, name string, slot, now time.Time) error
}

// Enqueuer is (*jobs.Queue).Enqueue: insert the job in tx, notify its lane after COMMIT.
type Enqueuer interface {
	Enqueue(ctx context.Context, tx store.Tx, spec jobs.Spec) (inserted bool, err error)
}

// Entry is one registered schedule. Job is a jobs builder (jobs.IngestNews,
// jobs.DailyBrief, …), so the key of a slot is fixed by the jobs package.
// AIGated entries pass in memory only while AI is disabled (D-064, D-109).
type Entry struct {
	Name    string
	When    Schedule
	Job     func(slot time.Time) jobs.Spec
	AIGated bool
}

const (
	// slotWriteTimeout bounds one slot's BEGIN + statements, detached from
	// the caller's cancellation like the lane's claim (D-298); COMMIT/ROLLBACK
	// add WithTx's own ≤ 10 s.
	slotWriteTimeout = 5 * time.Second
	loopInterval     = time.Minute
)

// Schedule names are spelled the same in the DB, logs and config (snake_case).
var namePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

type entry struct {
	Entry
	last time.Time // last handled slot (UTC); zero = never ran
}

// Scheduler keeps every schedule's last slot in memory, so a due-check that
// finds nothing due makes no DB call (D-012, D-037). Build one in main.go.
type Scheduler struct {
	store     Store
	queue     Enqueuer
	clock     clock.Clock
	aiEnabled bool
	tick      time.Duration // loopInterval; tests shorten it

	// lock serialises Register, Load, DueCheck and Stop (the minute loop and
	// POST /internal/tick may overlap). It is held across a due slot's write on
	// purpose: two due-checks must not enqueue the same slot (D-317, D-329).
	// A buffered channel of size 1 is a mutex a waiter can abandon: DueCheck
	// gives up when its ctx is done (D-356).
	// Java comparison: ReentrantLock.lockInterruptibly() / tryLock(timeout).
	lock    chan struct{}
	entries []entry
	loaded  bool
	stopped bool // set by Stop: every later DueCheck is refused
}

// New builds a scheduler with no schedule. aiEnabled is decided once at boot (D-064).
func New(s Store, q Enqueuer, c clock.Clock, aiEnabled bool) (*Scheduler, error) {
	switch {
	case s == nil:
		return nil, errors.New("scheduler: new: nil store")
	case q == nil:
		return nil, errors.New("scheduler: new: nil enqueuer")
	case c == nil:
		return nil, errors.New("scheduler: new: nil clock")
	}
	return &Scheduler{store: s, queue: q, clock: c, aiEnabled: aiEnabled, tick: loopInterval, lock: make(chan struct{}, 1)}, nil
}

func (s *Scheduler) acquire() { s.lock <- struct{}{} }
func (s *Scheduler) release() { <-s.lock }

// Register adds a schedule. It must be called before Load.
func (s *Scheduler) Register(e Entry) error {
	s.acquire()
	defer s.release()
	if s.loaded {
		return fmt.Errorf("scheduler: register %q: after load", e.Name)
	}
	if !namePattern.MatchString(e.Name) {
		return fmt.Errorf("scheduler: register %q: name must be snake_case", e.Name)
	}
	for _, x := range s.entries {
		if x.Name == e.Name {
			return fmt.Errorf("scheduler: register %q: duplicate name", e.Name)
		}
	}
	if e.When == nil {
		return fmt.Errorf("scheduler: register %q: nil schedule", e.Name)
	}
	if err := e.When.validate(); err != nil {
		return fmt.Errorf("scheduler: register %q: %w", e.Name, err)
	}
	if e.Job == nil {
		return fmt.Errorf("scheduler: register %q: nil job builder", e.Name)
	}
	s.entries = append(s.entries, entry{Entry: e})
	return nil
}

// Len is the number of registered schedules.
func (s *Scheduler) Len() int {
	s.acquire()
	defer s.release()
	return len(s.entries)
}

// Load reads every schedule's last slot from schedule_runs (one query; none
// when nothing is registered). A DB error fails the boot, like boot recovery
// (D-297). A schedule without a row has never run: its most recent slot is
// enqueued at the first due-check (D-318).
func (s *Scheduler) Load(ctx context.Context) error {
	s.acquire()
	defer s.release()
	if s.loaded {
		return errors.New("scheduler: load: already loaded")
	}
	if len(s.entries) > 0 {
		runs, err := s.store.ListScheduleRuns(ctx)
		if err != nil {
			return fmt.Errorf("scheduler: load schedule_runs: %w", err)
		}
		last := make(map[string]time.Time, len(runs))
		for _, r := range runs {
			last[r.Name] = r.LastSlot.UTC()
		}
		now := s.clock.Now()
		logger := logx.From(ctx)
		for i := range s.entries {
			e := &s.entries[i]
			e.last = last[e.Name] // rows of unregistered names are ignored
			var lastSlot any      // nil → JSON null: the schedule never ran
			if !e.last.IsZero() {
				lastSlot = e.last.Format(time.RFC3339)
			}
			logger.Info("schedule loaded",
				logx.KeySchedule, e.Name,
				logx.KeyJobKind, string(e.Job(now).Kind),
				logx.KeyLastSlot, lastSlot,
				logx.KeyNextSlot, e.When.Next(now).Format(time.RFC3339),
			)
			// A last_slot after now (a clock that ran ahead, a restored DB, a
			// hand-edited row) silences the schedule until wall time passes it
			// (DW-83 b, D-342). Only made visible here; behaviour is unchanged.
			if e.last.After(now) {
				logger.Warn("schedule last_slot in future",
					logx.KeySchedule, e.Name,
					logx.KeyLastSlot, e.last.Format(time.RFC3339),
					logx.KeyNextSlot, e.When.Next(now).Format(time.RFC3339),
				)
			}
		}
	}
	s.loaded = true
	return nil
}

// DueCheck enqueues the most recent slot of every due schedule, one
// transaction per slot (job + schedule_runs row). A schedule is due when its
// most recent slot is after its last handled slot; a non-due schedule makes no
// DB call. enqueued counts newly inserted jobs; err joins the per-schedule
// errors (already logged) and ctx.Err() if it stopped early. Called by the
// minute loop and by POST /internal/tick (Story 4.6).
func (s *Scheduler) DueCheck(ctx context.Context) (enqueued int, err error) {
	select {
	case s.lock <- struct{}{}:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	defer s.release()
	if s.stopped {
		return 0, fmt.Errorf("scheduler: due-check: %w", domain.ErrShuttingDown)
	}
	if !s.loaded {
		return 0, errors.New("scheduler: due-check before load")
	}
	now := s.clock.Now()
	var errs []error
	for i := range s.entries {
		e := &s.entries[i]
		slot := e.When.MostRecentSlot(now)
		if !slot.After(e.last) {
			continue // not due: memory only, no DB call
		}
		logger := logx.From(ctx).With(logx.KeySchedule, e.Name, logx.KeySlot, slot.Format(time.RFC3339))
		if e.AIGated && !s.aiEnabled {
			e.last = slot // D-109: no job, no schedule_runs write, no DB wake
			logger.Debug("schedule slot skipped")
			continue
		}
		if err := ctx.Err(); err != nil {
			errs = append(errs, err) // stopping: start no new write
			break
		}
		// Catch-up (D-318): only the most recent missed slot is enqueued; say
		// so when slots in between were skipped.
		catchUp := !e.last.IsZero() && e.When.Next(e.last).Before(slot)
		spec := e.Job(slot)
		inserted, err := s.writeSlot(ctx, e.Name, slot, now, spec)
		if err != nil {
			logger.Warn("schedule enqueue failed", logx.KeyErr, err.Error())
			errs = append(errs, fmt.Errorf("scheduler: %s slot %s: %w", e.Name, slot.Format(time.RFC3339), err))
			continue // last unchanged: retried at the next due-check
		}
		e.last = slot
		if inserted {
			enqueued++
			logger.Info("schedule slot enqueued", logx.KeyJobKind, string(spec.Kind), logx.KeyCatchUp, catchUp)
		} else {
			// Same kind + key already queued (overlapping schedules, or a lost
			// schedule_runs row): the slot is handled, its row still advances.
			logger.Info("schedule slot duplicate", logx.KeyJobKind, string(spec.Kind))
		}
	}
	return enqueued, errors.Join(errs...)
}

// Stop refuses every later DueCheck (shutdown step 1, DW-82). It waits for an
// in-flight due-check's slot write (≤ ≈ 15 s), so no slot is enqueued after
// the lanes stop claiming.
// Java comparison: ExecutorService.shutdown(), which also rejects later
// submissions (RejectedExecutionException → 503 here).
func (s *Scheduler) Stop() {
	s.acquire()
	defer s.release()
	s.stopped = true
}

// Schedules lists the registered schedules and the job kind each enqueues,
// in registration order (GET /internal/stats).
func (s *Scheduler) Schedules() []domain.ScheduleRef {
	s.acquire()
	defer s.release()
	now := s.clock.Now()
	refs := make([]domain.ScheduleRef, 0, len(s.entries))
	for _, e := range s.entries {
		refs = append(refs, domain.ScheduleRef{Name: e.Name, Kind: string(e.Job(now).Kind)})
	}
	return refs
}

// writeSlot is the one transaction per due slot (transactional outbox, D-014):
// the job and the schedule_runs row commit together or not at all. Detached
// and bounded like the lane's claim (D-298): a stop does not cut a write the
// server may already have committed. slotWriteTimeout bounds BEGIN and the
// statements; COMMIT/ROLLBACK get WithTx's own detached 10 s (txEndTimeout),
// so one slot write — and the lock hold — is ≤ ≈ 15 s. The lane is notified
// after COMMIT by Enqueue's own hook.
func (s *Scheduler) writeSlot(ctx context.Context, name string, slot, now time.Time, spec jobs.Spec) (bool, error) {
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), slotWriteTimeout)
	defer cancel()
	var inserted bool
	err := s.store.WithTx(wctx, func(tx store.Tx) error {
		var err error
		if inserted, err = s.queue.Enqueue(wctx, tx, spec); err != nil {
			return err
		}
		return s.store.UpsertScheduleRun(wctx, tx, name, slot, now)
	})
	return inserted, err
}

// Run is the minute loop: one due-check at once (boot catch-up), then one per
// tick, until ctx is cancelled; it returns after the in-flight due-check.
// Errors are logged by DueCheck. ≈ ScheduledExecutorService.scheduleAtFixedRate
// with an initial delay of 0; cancelling ctx ≈ shutdown() + awaitTermination.
func (s *Scheduler) Run(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	t := time.NewTicker(s.tick)
	defer t.Stop()
	_, _ = s.DueCheck(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_, _ = s.DueCheck(ctx)
		}
	}
}
