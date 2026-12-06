-- name: ListScheduleRuns :many
-- Scheduler boot load (D-012): the last enqueued slot of every schedule that
-- ever enqueued. A handful of rows; the scheduler ignores unknown names.
SELECT schedule_name, last_slot, last_enqueued_at
FROM schedule_runs
ORDER BY schedule_name;

-- name: UpsertScheduleRun :exec
-- Written in the same transaction as the slot's job (D-012, D-317): the row
-- and the job commit or roll back together. One instance, one scheduler
-- mutex: the new slot is always later, so a plain overwrite is enough.
INSERT INTO schedule_runs (schedule_name, last_slot, last_enqueued_at)
VALUES (sqlc.arg(schedule_name), sqlc.arg(last_slot), sqlc.arg(now))
ON CONFLICT (schedule_name) DO UPDATE SET
    last_slot        = EXCLUDED.last_slot,
    last_enqueued_at = EXCLUDED.last_enqueued_at;
