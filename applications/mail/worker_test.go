package mail

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

func TestMailQueueBoundsAndSeparatesSlowReceivers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		inbox, outbox := newMailQueue(2), newMailQueue(1)
		for id := int64(1); id <= 3; id++ {
			inbox.pending = append(inbox.pending, mailJob{
				key: mailKey{tenant: "tenant-a", channel: id},
				run: func(ctx context.Context) { <-ctx.Done() },
			})
		}
		sent := make(chan struct{})
		outbox.pending = []mailJob{{
			key: mailKey{tenant: "tenant-a"},
			run: func(context.Context) { close(sent) },
		}}
		inbox.start(ctx)
		outbox.start(ctx)
		synctest.Wait()
		if len(inbox.active) != 2 || len(inbox.pending) != 1 || inbox.pending[0].key.channel != 3 {
			t.Fatalf("unexpected inbound work: active=%v pending=%d", inbox.active, len(inbox.pending))
		}
		select {
		case <-sent:
		default:
			t.Error("outbound delivery blocked behind inbound work")
		}
		cancel()
		inbox.wait()
		outbox.wait()
		inbox.start(ctx)
		if len(inbox.active) != 0 || len(inbox.pending) != 1 {
			t.Error("cancelled scheduler started another job")
		}
	})
}

func TestPOP3DialHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := pop3Connect(ctx, "127.0.0.1", 995, "test", "test", []string{"127.0.0.1:995"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled dial returned %v", err)
	}
}
