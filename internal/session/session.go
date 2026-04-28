package session

import (
	"context"
	crypto_rand "crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/Bhattisahb121/cli-sidecar/internal/adapter"
)

const (
	StatusPending   = "pending"
	StatusRunning   = "running"
	StatusDone      = "done"
	StatusError     = "error"
	StatusCancelled = "cancelled"
)

// Session represents a single interaction with a CLI tool.
type Session struct {
	ID        string     `json:"id"`
	Tool      string     `json:"tool"`
	Prompt    string     `json:"prompt"`
	Output    string     `json:"output,omitempty"`
	Error     string     `json:"error,omitempty"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	DoneAt    *time.Time `json:"done_at,omitempty"`
}

type record struct {
	session  Session
	cancelFn context.CancelFunc
	done     chan struct{}
	doneOnce sync.Once
}

// Manager manages concurrent CLI sessions.
type Manager struct {
	mu       sync.RWMutex
	sessions map[string]*record
	registry *adapter.Registry
	counter  int64
	ttl      time.Duration
}

func generateSessionID() string {
	var b [16]byte
	crypto_rand.Read(b[:])
	return "sess_" + hex.EncodeToString(b[:])
}

// NewManager creates a new session manager.
func NewManager(registry *adapter.Registry) *Manager {
	return NewManagerWithTTL(registry, 0)
}

// NewManagerWithTTL creates a new session manager with optional cleanup TTL.
func NewManagerWithTTL(registry *adapter.Registry, ttl time.Duration) *Manager {
	return &Manager{
		sessions: make(map[string]*record),
		registry: registry,
		ttl:      ttl,
	}
}

// Create creates and starts a new session.
func (m *Manager) Create(tool, prompt string) (Session, error) {
	a, err := m.registry.Get(tool)
	if err != nil {
		return Session{}, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)

	m.mu.Lock()
	id := generateSessionID()
	rec := &record{
		session: Session{
			ID:        id,
			Tool:      tool,
			Prompt:    prompt,
			Status:    StatusPending,
			CreatedAt: time.Now(),
		},
		cancelFn: cancel,
		done:     make(chan struct{}),
	}
	snapshot := rec.session
	m.sessions[id] = rec
	m.mu.Unlock()

	go m.run(ctx, rec, a)

	return snapshot, nil
}

func (m *Manager) run(ctx context.Context, rec *record, a adapter.Adapter) {
	m.markRunning(rec)

	resp, err := a.Execute(ctx, rec.session.Prompt)

	if err != nil {
		m.finish(rec, StatusError, "", err.Error())
		return
	}

	if resp.Error != "" {
		m.finish(rec, StatusError, resp.Output, resp.Error)
		return
	}

	m.finish(rec, StatusDone, resp.Output, "")
}

// Stream creates a session and returns a streaming channel.
func (m *Manager) Stream(tool, prompt string) (string, <-chan adapter.StreamChunk, error) {
	a, err := m.registry.Get(tool)
	if err != nil {
		return "", nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)

	m.mu.Lock()
	id := generateSessionID()
	rec := &record{
		session: Session{
			ID:        id,
			Tool:      tool,
			Prompt:    prompt,
			Status:    StatusRunning,
			CreatedAt: time.Now(),
		},
		cancelFn: cancel,
		done:     make(chan struct{}),
	}
	m.sessions[id] = rec
	m.mu.Unlock()

	ch, err := a.Stream(ctx, prompt)
	if err != nil {
		cancel()
		m.finish(rec, StatusError, "", err.Error())
		return "", nil, err
	}

	outCh := make(chan adapter.StreamChunk, 64)
	go func() {
		defer close(outCh)
		defer cancel()

		var fullOutput string
		for chunk := range ch {
			select {
			case outCh <- chunk:
			case <-ctx.Done():
				m.finish(rec, StatusCancelled, fullOutput, "")
				return
			}
			if chunk.Text != "" {
				fullOutput += chunk.Text
			}
			if chunk.Done {
				if chunk.Error != "" {
					m.finish(rec, StatusError, fullOutput, chunk.Error)
				} else {
					m.finish(rec, StatusDone, fullOutput, "")
				}
				return
			}
		}

		m.finish(rec, StatusDone, fullOutput, "")
	}()

	return id, outCh, nil
}

// Get returns a session by ID.
func (m *Manager) Get(id string) (Session, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.sessions[id]
	if !ok {
		return Session{}, fmt.Errorf("session not found: %s", id)
	}
	return rec.session, nil
}

// Wait blocks until a session reaches a terminal state or ctx is cancelled.
func (m *Manager) Wait(ctx context.Context, id string) (Session, error) {
	m.mu.RLock()
	rec, ok := m.sessions[id]
	if !ok {
		m.mu.RUnlock()
		return Session{}, fmt.Errorf("session not found: %s", id)
	}
	done := rec.done
	m.mu.RUnlock()

	select {
	case <-done:
		return m.Get(id)
	case <-ctx.Done():
		return Session{}, ctx.Err()
	}
}

// Cancel cancels a running session.
func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.sessions[id]
	if !ok {
		return fmt.Errorf("session not found: %s", id)
	}
	if isTerminal(rec.session.Status) {
		return nil
	}
	if rec.cancelFn != nil {
		rec.cancelFn()
	}
	rec.session.Status = StatusCancelled
	now := time.Now()
	rec.session.DoneAt = &now
	rec.doneOnce.Do(func() { close(rec.done) })
	return nil
}

// List returns all sessions.
func (m *Manager) List() []Session {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]Session, 0, len(m.sessions))
	for _, rec := range m.sessions {
		result = append(result, rec.session)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	return result
}

// Delete removes a session.
func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.sessions[id]
	if !ok {
		return fmt.Errorf("session not found: %s", id)
	}
	if !isTerminal(rec.session.Status) {
		if rec.cancelFn != nil {
			rec.cancelFn()
		}
		rec.session.Status = StatusCancelled
		now := time.Now()
		rec.session.DoneAt = &now
		rec.doneOnce.Do(func() { close(rec.done) })
	}
	delete(m.sessions, id)
	return nil
}

// CleanupExpired removes terminal sessions older than the manager TTL.
func (m *Manager) CleanupExpired(now time.Time) int {
	if m.ttl <= 0 {
		return 0
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	removed := 0
	for id, rec := range m.sessions {
		if !isTerminal(rec.session.Status) || rec.session.DoneAt == nil {
			continue
		}
		if now.Sub(*rec.session.DoneAt) >= m.ttl {
			delete(m.sessions, id)
			removed++
		}
	}
	return removed
}

// StartCleanup starts a background cleanup loop until ctx is cancelled.
func (m *Manager) StartCleanup(ctx context.Context, interval time.Duration) {
	if m.ttl <= 0 {
		return
	}
	if interval <= 0 {
		interval = m.ttl / 2
		if interval <= 0 {
			interval = time.Minute
		}
	}

	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				m.CleanupExpired(now)
			}
		}
	}()
}

func (m *Manager) markRunning(rec *record) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.session.Status == StatusPending {
		rec.session.Status = StatusRunning
	}
}

func (m *Manager) finish(rec *record, status, output, errMsg string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if isTerminal(rec.session.Status) {
		rec.doneOnce.Do(func() { close(rec.done) })
		return
	}

	now := time.Now()
	rec.session.DoneAt = &now
	rec.session.Status = status
	rec.session.Output = output
	rec.session.Error = errMsg
	rec.doneOnce.Do(func() { close(rec.done) })
}

func isTerminal(status string) bool {
	return status == StatusDone || status == StatusError || status == StatusCancelled
}
