package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakePublisher struct {
	fail bool
	got  []map[string]any
}

func (f *fakePublisher) Publish(_ context.Context, _ string, fields map[string]any) (string, error) {
	if f.fail {
		return "", errors.New("redis is down")
	}
	f.got = append(f.got, fields)
	return "1-0", nil
}

func TestRawPublisher(t *testing.T) {
	ctx := context.Background()
	now := time.UnixMilli(5000)

	t.Run("publishes frames untouched and skips PONG", func(t *testing.T) {
		fake := &fakePublisher{}
		r := &rawPublisher{pub: fake}
		r.publish(ctx, []byte(`{"a":1}`), now)
		r.publish(ctx, []byte(`PONG`), now)

		if len(fake.got) != 1 {
			t.Fatalf("published %d frames, want 1", len(fake.got))
		}
		if fake.got[0]["data"] != `{"a":1}` || fake.got[0]["received_ms"] != int64(5000) {
			t.Errorf("fields = %v", fake.got[0])
		}
	})

	t.Run("a failure is counted and does not panic", func(t *testing.T) {
		r := &rawPublisher{pub: &fakePublisher{fail: true}}
		r.publish(ctx, []byte(`{}`), now)
		if r.dropped != 1 {
			t.Errorf("dropped = %d, want 1", r.dropped)
		}
	})

	t.Run("after a failure it pauses, then tries again", func(t *testing.T) {
		fake := &fakePublisher{fail: true}
		r := &rawPublisher{pub: fake}
		r.publish(ctx, []byte(`{}`), now) // fails, starts the pause
		fake.fail = false
		r.publish(ctx, []byte(`{}`), now.Add(time.Second)) // inside the pause: skipped
		if len(fake.got) != 0 {
			t.Fatal("published during the pause")
		}
		r.publish(ctx, []byte(`{}`), now.Add(cooldown+time.Second)) // after it: works
		if len(fake.got) != 1 {
			t.Fatalf("published %d frames after the pause, want 1", len(fake.got))
		}
	})

	t.Run("nil publisher does nothing", func(t *testing.T) {
		var r *rawPublisher
		r.publish(ctx, []byte(`{}`), now) // must not panic
	})
}
