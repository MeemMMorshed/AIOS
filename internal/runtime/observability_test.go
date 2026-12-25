package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/telemetry"
)

func TestObservedRuntimeAndSchedulerControls(t *testing.T) {
	h := telemetry.New(nil, nil)
	defer h.Close(context.Background())
	mock, _ := NewMock(1, 0)
	r, err := NewObserved(config.Defaults(), mock, h)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Shutdown(context.Background())
	a, err := r.Register(process.Spec{Name: "test", Type: "mock"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.SetPriority(a.RunID, 8); err != nil {
		t.Fatal(err)
	}
	if err = r.SetPolicy("priority"); err != nil {
		t.Fatal(err)
	}
	if r.Policy() != "priority" {
		t.Fatal(r.Policy())
	}
	if _, err = r.SetPriority(a.RunID, 10); err == nil {
		t.Fatal("accepted invalid priority")
	}
	if _, err = r.Start(a.RunID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err = r.Wait(ctx, a.RunID); err != nil {
		t.Fatal(err)
	}
	if err = r.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if len(h.Spans(a.RunID)) != 1 || h.Totals().Operations["registered"] != 1 {
		t.Fatal(h.Totals())
	}
	if _, err = r.SetPriority(a.RunID, 1); err == nil {
		t.Fatal("modified terminal run")
	}
}

func TestDurableTelemetryCountsCommittedCheckpoints(t *testing.T) {
	s, name := durableDB(t)
	h := telemetry.New(nil, nil)
	defer h.Close(context.Background())
	cfg := durableConfig("observed")
	cfg.Telemetry = h
	r := durablePool(t, s, cfg, counterProgram(name))
	a := durableRegister(t, r, name)
	if err := r.Control(context.Background(), a.ID, "start"); err != nil {
		t.Fatal(err)
	}
	if _, err := durableWait(t, r, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	counts := h.Totals().Operations
	if counts["checkpoint_committed"] != 3 || counts["recovery_claim"] != 0 {
		t.Fatal(counts)
	}
	spans := h.Spans(a.ID)
	if len(spans) != 6 {
		t.Fatal(spans)
	}
	for _, span := range spans {
		if span.RootID != a.RootID {
			t.Fatal("workflow correlation lost")
		}
	}
}
