package db

import (
	"context"
	"testing"
)

func TestOpenWALAndConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() { _ = d.Close() }()

	var mode string
	if err := d.SQL().QueryRow(`PRAGMA journal_mode;`).Scan(&mode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("expected wal mode, got %q", mode)
	}

	type sampleCfg struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	ctx := context.Background()
	want := sampleCfg{Host: "192.168.0.10", Port: 8096}
	if err := d.SetConfig(ctx, "test.cfg", want); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}

	var got sampleCfg
	ok, err := d.GetConfig(ctx, "test.cfg", &got)
	if err != nil || !ok {
		t.Fatalf("GetConfig: ok=%v err=%v", ok, err)
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
