// Package memory provides in-memory and shared memory implementations for agents.
package memory

import (
	"fmt"
	"strings"

	openmultiagent "open-multi-agent"
)

// SharedMemory is a namespaced shared memory for a team of agents.
//
// Writes are namespaced as <agentName>/<key> so entries from different agents
// never collide. Reads accept fully-qualified keys.
type SharedMemory struct {
	store *InMemoryStore
}

// NewSharedMemory creates a new SharedMemory backed by an InMemoryStore.
func NewSharedMemory() *SharedMemory {
	return &SharedMemory{store: NewInMemoryStore()}
}

// Write stores value under the namespaced key <agentName>/<key>.
func (m *SharedMemory) Write(agentName, key, value string, metadata map[string]any) error {
	namespacedKey := namespaceKey(agentName, key)
	meta := make(map[string]any)
	for k, v := range metadata {
		meta[k] = v
	}
	meta["agent"] = agentName
	return m.store.Set(namespacedKey, value, meta)
}

// Read returns the entry for a fully-qualified key (<agentName>/<key>).
// Returns nil, nil when the key is absent.
func (m *SharedMemory) Read(key string) (*openmultiagent.MemoryEntry, error) {
	return m.store.Get(key)
}

// ListAll returns every entry in the shared store, regardless of agent.
func (m *SharedMemory) ListAll() ([]*openmultiagent.MemoryEntry, error) {
	return m.store.List()
}

// ListByAgent returns all entries written by agentName.
func (m *SharedMemory) ListByAgent(agentName string) ([]*openmultiagent.MemoryEntry, error) {
	prefix := namespaceKey(agentName, "")
	all, err := m.store.List()
	if err != nil {
		return nil, err
	}
	var result []*openmultiagent.MemoryEntry
	for _, e := range all {
		if strings.HasPrefix(e.Key, prefix) {
			result = append(result, e)
		}
	}
	return result, nil
}

// GetSummary produces a human-readable markdown summary of all entries,
// grouped by agent. Returns an empty string when the store is empty.
func (m *SharedMemory) GetSummary() (string, error) {
	all, err := m.store.List()
	if err != nil {
		return "", err
	}
	if len(all) == 0 {
		return "", nil
	}

	// Group entries by agent name.
	type entry struct {
		localKey string
		value    string
	}
	byAgent := make(map[string][]entry)
	var agentOrder []string

	for _, e := range all {
		slashIdx := strings.Index(e.Key, "/")
		var agent, localKey string
		if slashIdx == -1 {
			agent = "_unknown"
			localKey = e.Key
		} else {
			agent = e.Key[:slashIdx]
			localKey = e.Key[slashIdx+1:]
		}
		if _, seen := byAgent[agent]; !seen {
			agentOrder = append(agentOrder, agent)
		}
		byAgent[agent] = append(byAgent[agent], entry{localKey, e.Value})
	}

	var sb strings.Builder
	sb.WriteString("## Shared Team Memory\n\n")
	for _, agent := range agentOrder {
		fmt.Fprintf(&sb, "### %s\n", agent)
		for _, en := range byAgent[agent] {
			displayValue := en.value
			if len(displayValue) > 200 {
				displayValue = displayValue[:197] + "…"
			}
			fmt.Fprintf(&sb, "- %s: %s\n", en.localKey, displayValue)
		}
		sb.WriteString("\n")
	}

	return strings.TrimRight(sb.String(), "\n"), nil
}

// GetStore returns the underlying MemoryStore interface.
func (m *SharedMemory) GetStore() openmultiagent.MemoryStore {
	return m.store
}

func namespaceKey(agentName, key string) string {
	return agentName + "/" + key
}
