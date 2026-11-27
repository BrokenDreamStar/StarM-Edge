package logger

import (
	"io"
	"log/slog"
	"testing"
)

func TestBufferRingAndSubscription(t *testing.T) {
	buffer := NewBuffer(2)
	buffer.Add(Entry{Message: "one"})
	buffer.Add(Entry{Message: "two"})
	buffer.Add(Entry{Message: "three"})

	entries := buffer.Snapshot()
	if len(entries) != 2 || entries[0].Message != "two" || entries[1].Message != "three" {
		t.Fatalf("unexpected snapshot: %#v", entries)
	}

	ch, cancel := buffer.Subscribe(1)
	defer cancel()
	buffer.Add(Entry{Message: "four"})
	entry := <-ch
	if entry.Message != "four" {
		t.Fatalf("unexpected entry: %#v", entry)
	}
}

func TestHandlerCapturesAttrs(t *testing.T) {
	buffer := NewBuffer(10)
	base := slog.NewTextHandler(io.Discard, nil)
	handler := NewHandler(base, buffer)
	log := slog.New(handler)
	log.With("component", "gateway").Info("started", "port", 80)

	entries := buffer.Snapshot()
	if len(entries) != 1 {
		t.Fatalf("expected one entry, got %d", len(entries))
	}
	entry := entries[0]
	if entry.Message != "started" || entry.Level != "INFO" {
		t.Fatalf("unexpected entry: %#v", entry)
	}
	if entry.Attrs["component"] != "gateway" || entry.Attrs["port"] != int64(80) {
		t.Fatalf("unexpected attrs: %#v", entry.Attrs)
	}
}
