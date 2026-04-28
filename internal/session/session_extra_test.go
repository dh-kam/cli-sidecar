package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Bhattisahb121/cli-sidecar/internal/adapter"
)

func TestSessionTTLExpiry(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "done"}, nil
		},
	})
	ttl := 50 * time.Millisecond
	manager := NewManagerWithTTL(registry, ttl)

	sess, err := manager.Create("fake", "ttl-test")
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}

	// Wait for the session to complete
	_, err = manager.Wait(context.Background(), sess.ID)
	if err != nil {
		t.Fatalf("Wait returned error: %v", err)
	}

	// The session should still exist immediately after completion
	_, err = manager.Get(sess.ID)
	if err != nil {
		t.Fatalf("session should still exist right after completion: %v", err)
	}

	// Wait for TTL to expire
	time.Sleep(ttl + 20*time.Millisecond)

	removed := manager.CleanupExpired(time.Now())
	if removed != 1 {
		t.Fatalf("expected 1 expired session removed, got %d", removed)
	}

	_, err = manager.Get(sess.ID)
	if err == nil {
		t.Fatal("expected session to be removed after TTL expiry")
	}
}

func TestWaitWithCancelledContext(t *testing.T) {
	release := make(chan struct{})
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			<-release
			return &adapter.Response{Output: "done"}, nil
		},
	})
	manager := NewManager(registry)

	sess, err := manager.Create("fake", "slow")
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	_, err = manager.Wait(ctx, sess.ID)
	if err == nil {
		t.Fatal("expected error from Wait with cancelled context")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	close(release) // cleanup
}

func TestConcurrentStartOnMultipleAdapters(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(
		fakeAdapter{
			name: "adapter-a",
			execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
				return &adapter.Response{Output: "a:" + prompt}, nil
			},
		},
		fakeAdapter{
			name: "adapter-b",
			execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
				return &adapter.Response{Output: "b:" + prompt}, nil
			},
		},
	)
	manager := NewManager(registry)

	var wg sync.WaitGroup
	results := make(chan Session, 10)

	for i := 0; i < 5; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			sess, err := manager.Create("adapter-a", "work")
			if err != nil {
				t.Errorf("Create adapter-a: %v", err)
				return
			}
			done, _ := manager.Wait(context.Background(), sess.ID)
			results <- done
		}()
		go func() {
			defer wg.Done()
			sess, err := manager.Create("adapter-b", "work")
			if err != nil {
				t.Errorf("Create adapter-b: %v", err)
				return
			}
			done, _ := manager.Wait(context.Background(), sess.ID)
			results <- done
		}()
	}

	wg.Wait()
	close(results)

	var count int
	for s := range results {
		count++
		if s.Status != StatusDone {
			t.Errorf("unexpected status %q for session %s", s.Status, s.ID)
		}
	}
	if count != 10 {
		t.Fatalf("expected 10 completed sessions, got %d", count)
	}
}

func TestDeleteNonExistentSession(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "done"}, nil
		},
	})
	manager := NewManager(registry)

	err := manager.Delete("nonexistent-session-id")
	if err == nil {
		t.Fatal("expected error when deleting non-existent session")
	}
}

func TestGetNonExistentSession(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "done"}, nil
		},
	})
	manager := NewManager(registry)

	_, err := manager.Get("nonexistent-session-id")
	if err == nil {
		t.Fatal("expected error when getting non-existent session")
	}
}

func TestCancelNotRunningSession(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "done"}, nil
		},
	})
	manager := NewManager(registry)

	sess, err := manager.Create("fake", "quick")
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}

	// Wait for the session to complete so it's no longer running
	_, err = manager.Wait(context.Background(), sess.ID)
	if err != nil {
		t.Fatalf("Wait returned error: %v", err)
	}

	// Cancelling a completed session should not panic and should return nil
	err = manager.Cancel(sess.ID)
	if err != nil {
		t.Fatalf("Cancel on completed session returned error: %v", err)
	}

	// Verify the session status was not overwritten
	current, err := manager.Get(sess.ID)
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if current.Status != StatusDone {
		t.Fatalf("expected status %q, got %q", StatusDone, current.Status)
	}
}

func TestCreateWithNonExistentAdapter(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters()
	manager := NewManager(registry)

	_, err := manager.Create("nonexistent", "prompt")
	if err == nil {
		t.Fatal("expected error when creating session with non-existent adapter")
	}
}

func TestCleanupExpiredWithNoTTL(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "done"}, nil
		},
	})
	manager := NewManager(registry) // TTL = 0

	sess, err := manager.Create("fake", "done")
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	_, err = manager.Wait(context.Background(), sess.ID)
	if err != nil {
		t.Fatalf("Wait returned error: %v", err)
	}

	// With TTL = 0, CleanupExpired should remove nothing
	removed := manager.CleanupExpired(time.Now())
	if removed != 0 {
		t.Fatalf("expected 0 removed with TTL=0, got %d", removed)
	}
}

func TestStartCleanupBackground(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "done"}, nil
		},
	})
	ttl := 10 * time.Millisecond
	manager := NewManagerWithTTL(registry, ttl)

	sess, err := manager.Create("fake", "bg-cleanup")
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	_, err = manager.Wait(context.Background(), sess.ID)
	if err != nil {
		t.Fatalf("Wait returned error: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	manager.StartCleanup(ctx, 20*time.Millisecond)

	// Wait enough time for background cleanup to run
	time.Sleep(100 * time.Millisecond)

	_, err = manager.Get(sess.ID)
	if err == nil {
		t.Fatal("expected session to be cleaned up by background cleaner")
	}
}

func TestStreamWithStreamError(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 2)
			ch <- adapter.StreamChunk{Text: "partial\n"}
			ch <- adapter.StreamChunk{Done: true, Error: "stream-failed"}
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
	if current.Status != StatusError {
		t.Fatalf("expected status %q, got %q", StatusError, current.Status)
	}
	if current.Error != "stream-failed" {
		t.Fatalf("expected error 'stream-failed', got %q", current.Error)
	}
}
