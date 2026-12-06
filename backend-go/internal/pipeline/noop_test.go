package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/jobs"
)

func noopJob(payload string) jobs.Job {
	return jobs.Job{ID: 9, Kind: jobs.KindNoop, Lane: jobs.LaneDefault, Payload: json.RawMessage(payload)}
}

func TestHandleNoopBadPayloadIsPermanent(t *testing.T) {
	t.Parallel()
	for _, payload := range []string{`nope`, `{"v":2,"mode":"done"}`, `{"v":1,"mode":"explode"}`, `{"v":1,"mode":"done","sleep_ms":60001}`} {
		job := noopJob(payload)
		_, decodeErr := jobs.DecodeNoop(job)
		if decodeErr == nil {
			t.Fatalf("DecodeNoop(%s) = nil error, want one", payload)
		}
		var buf bytes.Buffer
		if got, want := HandleNoop(handlerCtx(t, &buf), job), jobs.Permanent(decodeErr); !reflect.DeepEqual(got, want) {
			t.Errorf("HandleNoop(%s) = %+v, want %+v", payload, got, want)
		}
	}
}

func TestHandleNoopCancelledSleepRetries(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	ctx, cancel := context.WithCancel(handlerCtx(t, &buf))
	cancel() // before the call: the 60 s sleep must not happen
	res := make(chan jobs.Result, 1)
	go func() { res <- HandleNoop(ctx, noopJob(`{"v":1,"mode":"done","sleep_ms":60000}`)) }()
	var got jobs.Result
	select {
	case got = <-res:
	case <-time.After(time.Second):
		t.Fatal("HandleNoop did not return within 1s with a cancelled ctx, want an immediate return")
	}
	if want := jobs.Retry(fmt.Errorf("pipeline: noop: sleep: %w", context.Canceled)); !reflect.DeepEqual(got, want) {
		t.Errorf("HandleNoop() = %+v, want %+v", got, want)
	}
}

func TestHandleNoopModes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		payload string
		want    jobs.Result
	}{
		{"done", `{"v":1,"mode":"done"}`, jobs.Done("noop")},
		{"retry", `{"v":1,"mode":"retry"}`, jobs.Retry(errNoopRetry)},
		{"permanent", `{"v":1,"mode":"permanent"}`, jobs.Permanent(errNoopPermanent)},
		{"done after a short sleep", `{"v":1,"mode":"done","sleep_ms":1}`, jobs.Done("noop")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			if got := HandleNoop(handlerCtx(t, &buf), noopJob(tc.payload)); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("HandleNoop() = %+v, want %+v", got, tc.want)
			}
			if buf.Len() != 0 {
				t.Errorf("HandleNoop logged %q, want nothing (the lane logs the result)", buf.String())
			}
		})
	}
}

func TestRegisterNoopOnlyWhenEnabled(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	job := noopJob(`{"v":1,"mode":"done"}`)

	off := jobs.NewRegistry()
	if err := RegisterNoop(off, false); err != nil {
		t.Fatalf("RegisterNoop(false) = %v, want nil", err)
	}
	want := jobs.Permanent(fmt.Errorf("jobs: no handler registered for kind %q", "noop"))
	if got := off.Handle(handlerCtx(t, &buf), job); !reflect.DeepEqual(got, want) {
		t.Errorf("disabled: Handle() = %+v, want %+v", got, want)
	}

	on := jobs.NewRegistry()
	if err := RegisterNoop(on, true); err != nil {
		t.Fatalf("RegisterNoop(true) = %v, want nil", err)
	}
	if got := on.Handle(handlerCtx(t, &buf), job); !reflect.DeepEqual(got, jobs.Done("noop")) {
		t.Errorf("enabled: Handle() = %+v, want Done(noop)", got)
	}
	if err := RegisterNoop(on, true); err == nil {
		t.Error("second RegisterNoop(true) = nil, want the registry's duplicate error")
	}
}
