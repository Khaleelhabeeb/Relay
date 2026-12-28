package cli

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/khaleelhabeeb/relay/internal/store"
)

func TestWatchActivity(t *testing.T) {
	cfg, ids := setup(t)
	ctx := t.Context()
	st, err := store.OpenTool(ctx, filepath.Join(filepath.Dir(cfg), "relay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now().Truncate(time.Millisecond)
	var previous map[string]store.EventActivity
	poll := func() string {
		t.Helper()
		rows, err := st.RecentActivity(ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		previous, err = printActivity(&out, rows, previous, now, false)
		if err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	out := poll()
	for _, want := range []string{"exhausted", "unresolved", "charge.success", ids["matched"], "app_a"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	for _, hidden := range []string{"APPA_1", "ED_2", "\033", "reference"} {
		if strings.Contains(out, hidden) {
			t.Fatalf("unexpected %q in %s", hidden, out)
		}
	}
	if err := st.RetryDelivery(ctx, ids["delivery"], now.Add(30*time.Second)); err != nil {
		t.Fatal(err)
	}
	if out := poll(); strings.Count(out, "\n") != 1 || !strings.Contains(out, "retry in 30s") {
		t.Fatal(out)
	}
	now = now.Add(time.Minute)
	if out := poll(); out != "" {
		t.Fatalf("repeated unchanged rows: %s", out)
	}
	claims, err := st.ClaimDue(ctx, "watch", now, now.Add(time.Minute), 1)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim: %v %v", claims, err)
	}
	if err := st.CompleteAttempt(ctx, store.AttemptResult{DeliveryID: claims[0].ID, AttemptID: claims[0].AttemptID, Owner: "watch", FinishedAt: now.Add(42 * time.Millisecond), Duration: 42 * time.Millisecond, HTTPStatus: 200, Status: store.DeliveryDelivered}); err != nil {
		t.Fatal(err)
	}
	if out := poll(); strings.Count(out, "\n") != 1 || !strings.Contains(out, "delivered 42ms") {
		t.Fatal(out)
	}
}

func TestWatchInitialWindow(t *testing.T) {
	events := make([]store.EventActivity, 11)
	for i := range events {
		events[i] = store.EventActivity{ID: fmt.Sprint(i), Routing: "unresolved", EventType: "bad\n\033[2J"}
	}
	var out bytes.Buffer
	prev, err := printActivity(&out, events, nil, time.Now(), true)
	if err != nil || len(prev) != 11 || strings.Count(out.String(), "\n") != 10 || strings.Contains(out.String(), "\033[2J") || !strings.Contains(out.String(), "\033[33m") {
		t.Fatalf("%v: %s", err, out.String())
	}
}

type watchOutput struct {
	bytes.Buffer
	cancel context.CancelFunc
}

func (o *watchOutput) Write(p []byte) (int, error) {
	o.cancel()
	return o.Buffer.Write(p)
}

func TestWatchCommandStopsOnCancel(t *testing.T) {
	cfg, ids := setup(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	out := &watchOutput{cancel: cancel}
	cmd := NewRoot()
	cmd.SetOut(out)
	cmd.SetArgs([]string{"events", "watch", "-c", cfg})
	if err := cmd.ExecuteContext(ctx); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != context.Canceled || !strings.Contains(out.String(), ids["matched"]) || strings.Contains(out.String(), "\033") {
		t.Fatalf("watch ended with %v, output %q", ctx.Err(), out.String())
	}
}
