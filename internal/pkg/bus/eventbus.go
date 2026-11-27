package bus

import (
	"sync"
)

// Topic names used to invalidate in-memory gateway state.
type Topic string

const (
	TopicGatewayReload Topic = "gateway.reload"
	TopicStreamReload  Topic = "stream.reload"
	TopicCertReload    Topic = "cert.reload"
	TopicDdnsSync      Topic = "ddns.sync"
	TopicTunnelReload  Topic = "tunnel.reload"
	TopicTunnelStatus  Topic = "tunnel.status"
	// TopicResourceChanged 在运行期数据变化时发布，供前端静默刷新列表。
	TopicResourceChanged Topic = "resource.changed"
)

// ResourceChange 描述哪一类资源发生了变化。
type ResourceChange struct {
	Resource string
}

// Event is delivered to subscribers of a topic.
type Event struct {
	Topic   Topic
	Payload any
}

// EventBus is a small in-process pub/sub hub. Publishing never blocks: a slow
// subscriber drops events instead of stalling a CRUD request.
type EventBus struct {
	mu     sync.RWMutex
	subs   map[Topic]map[chan Event]struct{}
	closed bool
}

func New() *EventBus {
	return &EventBus{subs: make(map[Topic]map[chan Event]struct{})}
}

// Subscribe returns a channel and an idempotent cancel function.
func (b *EventBus) Subscribe(topic Topic, buffer int) (<-chan Event, func()) {
	if buffer < 1 {
		buffer = 1
	}
	ch := make(chan Event, buffer)

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	if b.subs[topic] == nil {
		b.subs[topic] = make(map[chan Event]struct{})
	}
	b.subs[topic][ch] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			if set, ok := b.subs[topic]; ok {
				if _, exists := set[ch]; exists {
					delete(set, ch)
					close(ch)
				}
				if len(set) == 0 {
					delete(b.subs, topic)
				}
			}
			b.mu.Unlock()
		})
	}
	return ch, cancel
}

// Publish sends an event to all current subscribers without blocking.
func (b *EventBus) Publish(topic Topic, payload any) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return
	}
	for ch := range b.subs[topic] {
		select {
		case ch <- Event{Topic: topic, Payload: payload}:
		default:
		}
	}
}

// Close closes all subscriber channels.
func (b *EventBus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for topic, set := range b.subs {
		for ch := range set {
			close(ch)
		}
		delete(b.subs, topic)
	}
}
