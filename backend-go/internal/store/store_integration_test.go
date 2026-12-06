//go:build integration

package store

import (
	"context"
	"testing"
)

func TestReadyAgainstPostgres(t *testing.T) {
	s, err := Open(context.Background(), testURL(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Ready(context.Background()); err != nil {
		t.Fatalf("Ready() on an open pool = %v", err)
	}
	s.Close()
	if err := s.Ready(context.Background()); err == nil {
		t.Fatal("Ready() on a closed pool = nil, want an error")
	}
}

func TestPoolRunsInExecMode(t *testing.T) {
	s := openTestStore(t)
	if got := s.pool.Config().ConnConfig.DefaultQueryExecMode; got.String() != "exec" {
		t.Errorf("pool exec mode = %v, want exec (D-100)", got)
	}
}
