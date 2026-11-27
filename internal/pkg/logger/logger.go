package logger

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
)

// Entry is a structured log record retained in memory and streamed to the UI.
type Entry struct {
	Time    time.Time      `json:"time"`
	Level   string         `json:"level"`
	Message string         `json:"message"`
	Attrs   map[string]any `json:"attrs,omitempty"`
}

// Buffer is a bounded, concurrency-safe in-memory log store with live subscribers.
type Buffer struct {
	mu       sync.RWMutex
	capacity int
	entries  []Entry
	subs     map[chan Entry]struct{}
}

func NewBuffer(capacity int) *Buffer {
	if capacity < 1 {
		capacity = 1
	}
	return &Buffer{
		capacity: capacity,
		entries:  make([]Entry, 0, capacity),
		subs:     make(map[chan Entry]struct{}),
	}
}

// Add appends an entry and broadcasts it without blocking.
func (b *Buffer) Add(entry Entry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.entries) == b.capacity {
		copy(b.entries, b.entries[1:])
		b.entries[len(b.entries)-1] = entry
	} else {
		b.entries = append(b.entries, entry)
	}
	for ch := range b.subs {
		select {
		case ch <- entry:
		default:
		}
	}
}

// Snapshot returns the retained entries in chronological order.
func (b *Buffer) Snapshot() []Entry {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]Entry, len(b.entries))
	copy(out, b.entries)
	return out
}

// Subscribe returns a live stream and an idempotent cancel function.
func (b *Buffer) Subscribe(buffer int) (<-chan Entry, func()) {
	if buffer < 1 {
		buffer = 1
	}
	ch := make(chan Entry, buffer)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			if _, ok := b.subs[ch]; ok {
				delete(b.subs, ch)
				close(ch)
			}
			b.mu.Unlock()
		})
	}
	return ch, cancel
}

// Handler fans a slog record out to the wrapped handler and the ring buffer.
type Handler struct {
	next   slog.Handler
	buffer *Buffer
	attrs  []slog.Attr
	groups []string
}

func NewHandler(next slog.Handler, buffer *Buffer) *Handler {
	return &Handler{next: next, buffer: buffer}
}

func (h *Handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *Handler) Handle(ctx context.Context, record slog.Record) error {
	entry := Entry{
		Time:    record.Time,
		Level:   record.Level.String(),
		Message: record.Message,
	}
	if len(h.attrs) > 0 || record.NumAttrs() > 0 {
		entry.Attrs = make(map[string]any)
		for _, attr := range h.attrs {
			addAttr(entry.Attrs, h.groups, attr)
		}
		record.Attrs(func(attr slog.Attr) bool {
			addAttr(entry.Attrs, h.groups, attr)
			return true
		})
	}
	h.buffer.Add(entry)
	return h.next.Handle(ctx, record)
}

func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clone := *h
	clone.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	return &clone
}

func (h *Handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	clone := *h
	clone.groups = append(append([]string(nil), h.groups...), name)
	return &clone
}

func addAttr(dst map[string]any, groups []string, attr slog.Attr) {
	attr.Value = attr.Value.Resolve()
	if attr.Equal(slog.Attr{}) {
		return
	}
	key := attr.Key
	if len(groups) > 0 {
		key = strings.Join(append(append([]string(nil), groups...), key), ".")
	}
	// error 值直接存字符串，否则 JSON 序列化后只剩 {}，前端显示成 [object Object]。
	if attr.Value.Kind() == slog.KindAny {
		if err, ok := attr.Value.Any().(error); ok {
			dst[key] = err.Error()
			return
		}
	}
	if attr.Value.Kind() == slog.KindGroup {
		for _, child := range attr.Value.Group() {
			addAttr(dst, append(append([]string(nil), groups...), attr.Key), child)
		}
		return
	}
	dst[key] = attr.Value.Any()
}

// New builds the application logger writing text to stdout and records to buf.
func New(ringSize int) (*slog.Logger, *Buffer) {
	buffer := NewBuffer(ringSize)
	text := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	return slog.New(NewHandler(text, buffer)), buffer
}
