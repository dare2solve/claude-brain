// Package team provides inter-agent messaging and team coordination.
package team

import (
	"sync"
	"sync/atomic"

	"github.com/google/uuid"
	"time"
)

// Message is a single message exchanged between agents (or broadcast to all).
type Message struct {
	ID        string
	From      string
	To        string // agent name, or "*" for broadcast
	Content   string
	Timestamp time.Time
}

// isAddressedTo returns true when message is addressed to agentName.
func isAddressedTo(msg *Message, agentName string) bool {
	if msg.To == "*" {
		return msg.From != agentName
	}
	return msg.To == agentName
}

// MessageBus is an in-memory message bus for inter-agent communication.
// Agents can send point-to-point messages or broadcasts. Subscribers are
// notified synchronously when a new message arrives addressed to them.
type MessageBus struct {
	mu          sync.RWMutex
	messages    []*Message
	readState   map[string]map[string]bool // agentName → set of message IDs
	subscribers map[string]map[uint64]func(*Message)
	nextSubID   uint64
}

// NewMessageBus creates an empty MessageBus.
func NewMessageBus() *MessageBus {
	return &MessageBus{
		readState:   make(map[string]map[string]bool),
		subscribers: make(map[string]map[uint64]func(*Message)),
	}
}

// Send sends a point-to-point message from `from` to `to`.
// Returns the persisted Message.
func (b *MessageBus) Send(from, to, content string) *Message {
	msg := &Message{
		ID:        uuid.New().String(),
		From:      from,
		To:        to,
		Content:   content,
		Timestamp: time.Now(),
	}
	b.persist(msg)
	return msg
}

// Broadcast sends a message from `from` to all other agents (To == "*").
func (b *MessageBus) Broadcast(from, content string) *Message {
	return b.Send(from, "*", content)
}

// GetUnread returns messages not yet read by agentName.
func (b *MessageBus) GetUnread(agentName string) []*Message {
	b.mu.RLock()
	defer b.mu.RUnlock()
	read := b.readState[agentName]
	var result []*Message
	for _, msg := range b.messages {
		if isAddressedTo(msg, agentName) && (read == nil || !read[msg.ID]) {
			result = append(result, msg)
		}
	}
	return result
}

// GetAll returns every message (read or unread) addressed to agentName.
func (b *MessageBus) GetAll(agentName string) []*Message {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var result []*Message
	for _, msg := range b.messages {
		if isAddressedTo(msg, agentName) {
			result = append(result, msg)
		}
	}
	return result
}

// MarkRead marks a set of message IDs as read for agentName.
func (b *MessageBus) MarkRead(agentName string, messageIDs []string) {
	if len(messageIDs) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.readState[agentName] == nil {
		b.readState[agentName] = make(map[string]bool)
	}
	for _, id := range messageIDs {
		b.readState[agentName][id] = true
	}
}

// GetConversation returns all messages between agent1 and agent2 (either direction).
func (b *MessageBus) GetConversation(agent1, agent2 string) []*Message {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var result []*Message
	for _, msg := range b.messages {
		if (msg.From == agent1 && msg.To == agent2) || (msg.From == agent2 && msg.To == agent1) {
			result = append(result, msg)
		}
	}
	return result
}

// Subscribe subscribes to new messages addressed to agentName.
// Returns an unsubscribe function.
func (b *MessageBus) Subscribe(agentName string, callback func(*Message)) func() {
	id := atomic.AddUint64(&b.nextSubID, 1)
	b.mu.Lock()
	if b.subscribers[agentName] == nil {
		b.subscribers[agentName] = make(map[uint64]func(*Message))
	}
	b.subscribers[agentName][id] = callback
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.subscribers[agentName], id)
		b.mu.Unlock()
	}
}

// ---------------------------------------------------------------------------
// Private
// ---------------------------------------------------------------------------

func (b *MessageBus) persist(msg *Message) {
	b.mu.Lock()
	b.messages = append(b.messages, msg)
	b.mu.Unlock()
	b.notifySubscribers(msg)
}

func (b *MessageBus) notifySubscribers(msg *Message) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if msg.To != "*" {
		b.fireCallbacks(msg.To, msg)
		return
	}
	// Broadcast: notify everyone except the sender.
	for agentName := range b.subscribers {
		if agentName != msg.From {
			b.fireCallbacks(agentName, msg)
		}
	}
}

func (b *MessageBus) fireCallbacks(agentName string, msg *Message) {
	for _, cb := range b.subscribers[agentName] {
		cb(msg)
	}
}
