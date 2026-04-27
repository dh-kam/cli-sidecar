package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bhattisahb121/cli-sidecar/internal/adapter"
)

type fakeAdapter struct {
	name    string
	execute func(context.Context, string) (*adapter.Response, error)
	stream  func(context.Context, string) (<-chan adapter.StreamChunk, error)
}

func (f fakeAdapter) Name() string { return f.name }

func (f fakeAdapter) Execute(ctx context.Context, prompt string) (*adapter.Response, error) {
	return f.execute(ctx, prompt)
}

func (f fakeAdapter) Stream(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
	return f.stream(ctx, prompt)
}

func (f fakeAdapter) Available() bool { return true }

func TestCreateWaitAndSnapshot(t *testing.T) {
	release := make(chan struct{})
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			<-release
			return &adapter.Response{Output: prompt + " done"}, nil
		},
	})
	manager := NewManager(registry)

	sess, err := manager.Create("fake", "work")
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}

	snapshot, err := manager.Get(sess.ID)
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	snapshot.Status = "mutated"

	again, err := manager.Get(sess.ID)
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if again.Status == "mutated" {
		t.Fatal("Get returned mutable internal session state")
	}

	close(release)
	done, err := manager.Wait(context.Background(), sess.ID)
	if err != nil {
		t.Fatalf("Wait returned error: %v", err)
	}
	if done.Status != StatusDone || done.Output != "work done" {
		t.Fatalf("unexpected completed session: %+v", done)
	}
}

func TestCancelIsTerminal(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			<-ctx.Done()
			return &adapter.Response{Error: "adapter noticed cancellation"}, nil
		},
	})
	manager := NewManager(registry)

	sess, err := manager.Create("fake", "slow")
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if err := manager.Cancel(sess.ID); err != nil {
		t.Fatalf("Cancel returned error: %v", err)
	}

	time.Sleep(20 * time.Millisecond)

	current, err := manager.Get(sess.ID)
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if current.Status != StatusCancelled {
		t.Fatalf("cancelled session was overwritten: %+v", current)
	}

	waited, err := manager.Wait(context.Background(), sess.ID)
	if err != nil {
		t.Fatalf("Wait returned error: %v", err)
	}
	if waited.Status != StatusCancelled {
		t.Fatalf("Wait returned non-cancelled session: %+v", waited)
	}
}

func TestStreamRecordsOutputAndErrors(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 3)
			ch <- adapter.StreamChunk{Text: "one\n"}
			ch <- adapter.StreamChunk{Text: "two\n"}
			ch <- adapter.StreamChunk{Done: true}
			close(ch)
			return ch, nil
		},
	})
	manager := NewManager(registry)

	id, chunks, err := manager.Stream("fake", "stream")
	if err != nil {
		t.Fatalf("Stream returned error: %v", err)
	}
	for range chunks {
	}

	current, err := manager.Wait(context.Background(), id)
	if err != nil {
		t.Fatalf("Wait returned error: %v", err)
	}
	if current.Status != StatusDone || current.Output != "one\ntwo\n" {
		t.Fatalf("unexpected streamed session: %+v", current)
	}
}

func TestStreamStartError(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			return nil, errors.New("boom")
		},
	})
	manager := NewManager(registry)

	if _, _, err := manager.Stream("fake", "stream"); err == nil {
		t.Fatal("expected stream start error")
	}
}

func TestListNewestFirst(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: prompt}, nil
		},
	})
	manager := NewManager(registry)

	first, err := manager.Create("fake", "first")
	if err != nil {
		t.Fatalf("Create first: %v", err)
	}
	time.Sleep(time.Millisecond)
	second, err := manager.Create("fake", "second")
	if err != nil {
		t.Fatalf("Create second: %v", err)
	}

	sessions := manager.List()
	if len(sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(sessions))
	}
	if sessions[0].ID != second.ID || sessions[1].ID != first.ID {
		t.Fatalf("sessions not sorted newest first: %+v", sessions)
	}
}

func TestCleanupExpiredRemovesOnlyTerminalSessions(t *testing.T) {
	release := make(chan struct{})
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			if prompt == "running" {
				<-release
			}
			return &adapter.Response{Output: prompt}, nil
		},
	})
	manager := NewManagerWithTTL(registry, time.Millisecond)

	doneSession, err := manager.Create("fake", "done")
	if err != nil {
		t.Fatalf("Create done: %v", err)
	}
	if _, err := manager.Wait(context.Background(), doneSession.ID); err != nil {
		t.Fatalf("Wait done: %v", err)
	}

	runningSession, err := manager.Create("fake", "running")
	if err != nil {
		t.Fatalf("Create running: %v", err)
	}

	removed := manager.CleanupExpired(time.Now().Add(time.Second))
	if removed != 1 {
		t.Fatalf("expected 1 removed session, got %d", removed)
	}
	if _, err := manager.Get(doneSession.ID); err == nil {
		t.Fatal("expired terminal session still exists")
	}
	if _, err := manager.Get(runningSession.ID); err != nil {
		t.Fatalf("running session should not be removed: %v", err)
	}

	close(release)
}

func TestDeleteCancelsRunningSession(t *testing.T) {
	cancelled := make(chan struct{})
	release := make(chan struct{})
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			select {
			case <-ctx.Done():
				close(cancelled)
				<-release
				return &adapter.Response{Error: "cancelled"}, nil
			case <-release:
				return &adapter.Response{Output: "unexpected"}, nil
			}
		},
	})
	manager := NewManager(registry)

	sess, err := manager.Create("fake", "running")
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}

	deadline := time.After(2 * time.Second)
	for {
		current, err := manager.Get(sess.ID)
		if err != nil {
			t.Fatalf("Get returned error: %v", err)
		}
		if current.Status == StatusRunning {
			break
		}
		select {
		case <-deadline:
			t.Fatal("session did not become running")
		default:
			time.Sleep(time.Millisecond)
		}
	}

	if err := manager.Delete(sess.ID); err != nil {
		t.Fatalf("Delete returned error: %v", err)
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("Delete did not cancel running session context")
	}
	close(release)

	if _, err := manager.Get(sess.ID); err == nil {
		t.Fatal("deleted session still exists")
	}
}

func TestCleanupExpiredBoundaryStatuses(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			switch prompt {
			case "error":
				return &adapter.Response{Error: "boom"}, nil
			default:
				return &adapter.Response{Output: prompt}, nil
			}
		},
	})
	manager := NewManagerWithTTL(registry, time.Second)

	doneSession, err := manager.Create("fake", "done")
	if err != nil {
		t.Fatalf("Create done: %v", err)
	}
	doneSession, err = manager.Wait(context.Background(), doneSession.ID)
	if err != nil {
		t.Fatalf("Wait done: %v", err)
	}

	errorSession, err := manager.Create("fake", "error")
	if err != nil {
		t.Fatalf("Create error: %v", err)
	}
	errorSession, err = manager.Wait(context.Background(), errorSession.ID)
	if err != nil {
		t.Fatalf("Wait error: %v", err)
	}

	if removed := manager.CleanupExpired(doneSession.DoneAt.Add(time.Second - time.Nanosecond)); removed != 0 {
		t.Fatalf("expected no removal before TTL boundary, got %d", removed)
	}
	if removed := manager.CleanupExpired(errorSession.DoneAt.Add(time.Second)); removed != 2 {
		t.Fatalf("expected done and error sessions removed at TTL boundary, got %d", removed)
	}
}
