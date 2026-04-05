// Package utils provides shared utilities for the multi-agent framework.
package utils

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	openmultiagent "open-multi-agent"
)

// Session is a saved snapshot of an agent conversation.
type Session struct {
	ID         string                       `json:"id"`
	AgentName  string                       `json:"agent_name"`
	Model      string                       `json:"model"`
	Messages   []openmultiagent.LLMMessage  `json:"messages"`
	TokenUsage openmultiagent.TokenUsage    `json:"token_usage"`
	CreatedAt  time.Time                    `json:"created_at"`
	UpdatedAt  time.Time                    `json:"updated_at"`
	Metadata   map[string]any               `json:"metadata,omitempty"`
}

// SessionStore persists and loads sessions from a directory on disk.
// Each session is stored as a single JSON file: <dir>/<id>.json
type SessionStore struct {
	dir string
}

// NewSessionStore creates a SessionStore backed by dir.
// The directory is created if it does not exist.
func NewSessionStore(dir string) (*SessionStore, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("session store: cannot create directory %s: %w", dir, err)
	}
	return &SessionStore{dir: dir}, nil
}

// Save writes (or overwrites) a session to disk.
func (s *SessionStore) Save(session *Session) error {
	if session.ID == "" {
		return fmt.Errorf("session store: session ID must not be empty")
	}
	session.UpdatedAt = time.Now()
	if session.CreatedAt.IsZero() {
		session.CreatedAt = session.UpdatedAt
	}

	b, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return fmt.Errorf("session store: marshal: %w", err)
	}

	path := s.path(session.ID)
	if err := os.WriteFile(path, b, 0644); err != nil {
		return fmt.Errorf("session store: write %s: %w", path, err)
	}
	return nil
}

// Load reads a session from disk by ID.
func (s *SessionStore) Load(id string) (*Session, error) {
	path := s.path(id)
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("session store: session %q not found", id)
		}
		return nil, fmt.Errorf("session store: read %s: %w", path, err)
	}

	var session Session
	if err := json.Unmarshal(b, &session); err != nil {
		return nil, fmt.Errorf("session store: unmarshal %s: %w", path, err)
	}
	return &session, nil
}

// List returns all session IDs stored in the directory.
func (s *SessionStore) List() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("session store: list %s: %w", s.dir, err)
	}

	var ids []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".json" {
			ids = append(ids, e.Name()[:len(e.Name())-5])
		}
	}
	return ids, nil
}

// Delete removes a session from disk.
func (s *SessionStore) Delete(id string) error {
	path := s.path(id)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("session store: delete %s: %w", path, err)
	}
	return nil
}

// NewSession constructs a fresh Session with a timestamped ID.
func NewSession(agentName, model string) *Session {
	now := time.Now()
	return &Session{
		ID:        fmt.Sprintf("%s-%d", agentName, now.UnixMilli()),
		AgentName: agentName,
		Model:     model,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// AppendMessages adds messages to the session and updates the token usage.
func (sess *Session) AppendMessages(messages []openmultiagent.LLMMessage, usage openmultiagent.TokenUsage) {
	sess.Messages = append(sess.Messages, messages...)
	sess.TokenUsage = openmultiagent.AddUsage(sess.TokenUsage, usage)
	sess.UpdatedAt = time.Now()
}

func (s *SessionStore) path(id string) string {
	return filepath.Join(s.dir, id+".json")
}
