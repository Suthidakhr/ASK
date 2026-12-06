package jobs

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
)

// Kind names a unit of background work; Lane names the worker pool that runs
// it. Both are spelled the same in the DB, logs and config.
type Kind string
type Lane string

const (
	KindIngestNews     Kind = "ingest_news"
	KindAnalyzeArticle Kind = "analyze_article"
	KindDailyBrief     Kind = "daily_brief"
	KindClusterThemes  Kind = "cluster_themes"
	KindHousekeeping   Kind = "housekeeping"
	// dev-only (Story 4.7, D-086): registered only with SEED_DEMO_DATA=true
	KindNoop Kind = "noop"

	LaneAnalysis Lane = "analysis"
	LaneDefault  Lane = "default"
)

// payloadVersion is the "v" every payload carries, so a later payload shape
// can be told apart from rows already queued under this one.
const payloadVersion = 1

// Max attempts per kind (architecture, jobs table per kind).
const (
	maxAttemptsIngest       = 3
	maxAttemptsAnalyze      = 5
	maxAttemptsBrief        = 5
	maxAttemptsThemes       = 5
	maxAttemptsHousekeeping = 3
)

// Handler timeouts per kind (architecture "Timeouts"); the context is created after the claim (D-066).
const (
	timeoutIngest       = 5 * time.Minute
	timeoutAnalyze      = 90 * time.Second
	timeoutBrief        = 3 * time.Minute
	timeoutThemes       = 3 * time.Minute
	timeoutHousekeeping = 2 * time.Minute
	timeoutNoop         = 2 * time.Minute
)

// timeoutOf returns the handler timeout of a kind; ok is false for an unknown kind.
func timeoutOf(k Kind) (time.Duration, bool) {
	switch k {
	case KindIngestNews:
		return timeoutIngest, true
	case KindAnalyzeArticle:
		return timeoutAnalyze, true
	case KindDailyBrief:
		return timeoutBrief, true
	case KindClusterThemes:
		return timeoutThemes, true
	case KindHousekeeping:
		return timeoutHousekeeping, true
	case KindNoop:
		return timeoutNoop, true
	default:
		return 0, false
	}
}

// LaneOf returns the lane a kind runs on; ok is false for an unknown kind.
func LaneOf(k Kind) (Lane, bool) {
	switch k {
	case KindAnalyzeArticle:
		return LaneAnalysis, true
	case KindIngestNews, KindDailyBrief, KindClusterThemes, KindHousekeeping, KindNoop:
		return LaneDefault, true
	default:
		return "", false
	}
}

// SlotKey is the idempotency key of a scheduled ingest: overlapping schedules
// that fire at the same instant collapse into one job.
func SlotKey(slot time.Time) string {
	return "slot:" + slot.UTC().Format(time.RFC3339)
}

// NewsPromptKey is the analysis key: one analysis per article per prompt version.
func NewsPromptKey(newsID, promptVersion string) string {
	return "news:" + newsID + ":prompt:" + promptVersion
}

// DateKey is the key of the once-a-day kinds: the Bangkok date of the slot.
func DateKey(slot time.Time) string {
	return "date:" + slot.In(clock.Bangkok).Format(time.DateOnly)
}

// Payloads carry ids only; handlers re-read state from the DB.
type AnalyzeArticlePayload struct {
	V      int    `json:"v"`
	NewsID string `json:"news_id"`
}

// SlotPayload is the payload of the scheduled kinds. Slot is stored as UTC.
type SlotPayload struct {
	V    int       `json:"v"`
	Slot time.Time `json:"slot"`
}

// NoopPayload is the payload of the dev-only noop kind (Story 4.7, D-367): Mode
// picks the result, SleepMS (optional, 0-60000) keeps the job running so a
// crash can be shown. There is no Spec builder: only hand-written SQL creates it.
type NoopPayload struct {
	V       int    `json:"v"`
	Mode    string `json:"mode"`
	SleepMS int    `json:"sleep_ms"`
}

// The three results a noop job can ask for.
const (
	NoopModeDone      = "done"
	NoopModeRetry     = "retry"
	NoopModePermanent = "permanent"
)

// maxNoopSleepMS stays below timeoutNoop, so only a cancelled ctx cuts a sleep short.
const maxNoopSleepMS = 60_000

func slotSpec(k Kind, key string, slot time.Time, maxAttempts int) Spec {
	return Spec{
		Kind:        k,
		Key:         key,
		Payload:     SlotPayload{V: payloadVersion, Slot: slot.UTC()},
		RunAt:       slot.UTC(),
		MaxAttempts: maxAttempts,
	}
}

func IngestNews(slot time.Time) Spec {
	return slotSpec(KindIngestNews, SlotKey(slot), slot, maxAttemptsIngest)
}

// AnalyzeArticle runs as soon as possible (RunAt zero = now); SortAt makes the
// analysis lane take the newest article first (D-066).
func AnalyzeArticle(newsID, promptVersion string, publishedAt time.Time) Spec {
	return Spec{
		Kind:        KindAnalyzeArticle,
		Key:         NewsPromptKey(newsID, promptVersion),
		Payload:     AnalyzeArticlePayload{V: payloadVersion, NewsID: newsID},
		SortAt:      publishedAt.UTC(),
		MaxAttempts: maxAttemptsAnalyze,
	}
}

func DailyBrief(slot time.Time) Spec {
	return slotSpec(KindDailyBrief, DateKey(slot), slot, maxAttemptsBrief)
}

func ClusterThemes(slot time.Time) Spec {
	return slotSpec(KindClusterThemes, DateKey(slot), slot, maxAttemptsThemes)
}

func Housekeeping(slot time.Time) Spec {
	return slotSpec(KindHousekeeping, DateKey(slot), slot, maxAttemptsHousekeeping)
}

func DecodeAnalyzeArticle(j Job) (AnalyzeArticlePayload, error) {
	var p AnalyzeArticlePayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return AnalyzeArticlePayload{}, fmt.Errorf("jobs: decode %s payload of job %d: %w", j.Kind, j.ID, err)
	}
	if p.V != payloadVersion {
		return AnalyzeArticlePayload{}, fmt.Errorf("jobs: decode %s payload of job %d: unsupported version %d", j.Kind, j.ID, p.V)
	}
	if p.NewsID == "" {
		return AnalyzeArticlePayload{}, fmt.Errorf("jobs: decode %s payload of job %d: %w", j.Kind, j.ID, errors.New("news_id is empty"))
	}
	return p, nil
}

func DecodeSlot(j Job) (SlotPayload, error) {
	var p SlotPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return SlotPayload{}, fmt.Errorf("jobs: decode %s payload of job %d: %w", j.Kind, j.ID, err)
	}
	if p.V != payloadVersion {
		return SlotPayload{}, fmt.Errorf("jobs: decode %s payload of job %d: unsupported version %d", j.Kind, j.ID, p.V)
	}
	if p.Slot.IsZero() {
		return SlotPayload{}, fmt.Errorf("jobs: decode %s payload of job %d: %w", j.Kind, j.ID, errors.New("slot is missing"))
	}
	p.Slot = p.Slot.UTC()
	return p, nil
}

func DecodeNoop(j Job) (NoopPayload, error) {
	var p NoopPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return NoopPayload{}, fmt.Errorf("jobs: decode %s payload of job %d: %w", j.Kind, j.ID, err)
	}
	if p.V != payloadVersion {
		return NoopPayload{}, fmt.Errorf("jobs: decode %s payload of job %d: unsupported version %d", j.Kind, j.ID, p.V)
	}
	switch p.Mode {
	case NoopModeDone, NoopModeRetry, NoopModePermanent:
	default:
		return NoopPayload{}, fmt.Errorf("jobs: decode %s payload of job %d: unknown mode %q, want done, retry or permanent", j.Kind, j.ID, p.Mode)
	}
	if p.SleepMS < 0 || p.SleepMS > maxNoopSleepMS {
		return NoopPayload{}, fmt.Errorf("jobs: decode %s payload of job %d: sleep_ms %d out of range 0-60000", j.Kind, j.ID, p.SleepMS)
	}
	return p, nil
}
