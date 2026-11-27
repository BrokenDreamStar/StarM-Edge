package bus

import "testing"

func TestPublishSubscribe(t *testing.T) {
	b := New()
	defer b.Close()
	ch, cancel := b.Subscribe(TopicGatewayReload, 4)
	defer cancel()

	b.Publish(TopicGatewayReload, 42)
	event := <-ch
	if event.Topic != TopicGatewayReload || event.Payload != 42 {
		t.Fatalf("unexpected event: %#v", event)
	}
}

func TestSlowSubscriberDoesNotBlock(t *testing.T) {
	b := New()
	defer b.Close()
	ch, cancel := b.Subscribe(TopicStreamReload, 1)
	defer cancel()

	for i := 0; i < 5; i++ {
		b.Publish(TopicStreamReload, i)
	}
	<-ch // at least the first event arrives; publishing never blocked.
}

func TestCancelIsIdempotent(t *testing.T) {
	b := New()
	ch, cancel := b.Subscribe(TopicCertReload, 1)
	cancel()
	cancel()
	if _, ok := <-ch; ok {
		t.Fatal("expected closed channel")
	}
}
