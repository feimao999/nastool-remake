package logbus

import (
	"testing"
	"time"
)

func TestBusRingBufferAndSubscription(t *testing.T) {
	bus := New(3)
	ch, unsub := bus.Subscribe()
	defer unsub()

	bus.Info("mikan", "msg1")
	bus.Warn("transfer", "msg2")
	bus.Error("downloader", "msg3")
	bus.Info("system", "msg4")

	recent := bus.Recent("ALL", "all", 10)
	if len(recent) != 3 || recent[0].Message != "msg2" || recent[2].Message != "msg4" {
		t.Fatalf("unexpected ring buffer entries: %+v", recent)
	}
	errs := bus.Recent("ERROR", "all", 10)
	if len(errs) != 1 || errs[0].Message != "msg3" {
		t.Fatalf("expected filtered ERROR log, got %+v", errs)
	}

	select {
	case ev := <-ch:
		if ev.Message != "msg1" {
			t.Fatalf("expected first streamed event msg1, got %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for streamed log")
	}
}
