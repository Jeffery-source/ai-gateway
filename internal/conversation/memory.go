package conversation

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"sync"
	"time"

	"ai_gateway/internal/chat"
)

func newID() string {
	var random [16]byte
	rand.Read(random[:])
	return "conv_" + hex.EncodeToString(random[:])
}

type MemoryStore struct {
	mu            sync.RWMutex
	conversations map[string]*Conversation
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{conversations: make(map[string]*Conversation)}
}

func (s *MemoryStore) Create(model string) (*Conversation, error) {
	now := time.Now()
	conversation := Conversation{
		ID:        newID(),
		Model:     model,
		Messages:  []chat.Message{},
		CreatedAt: now,
		UpdatedAt: now,
	}
	snapshot := conversation

	s.mu.Lock()
	defer s.mu.Unlock()
	s.conversations[conversation.ID] = &conversation
	return &snapshot, nil
}

func (s *MemoryStore) Get(id string) (*Conversation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	conversation, ok := s.conversations[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}

	snapshot := *conversation
	snapshot.Messages = cloneMessages(conversation.Messages)
	return &snapshot, nil
}

func (s *MemoryStore) AppendMessages(id string, expectedLength int, messages []chat.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	conversation, ok := s.conversations[id]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if len(conversation.Messages) != expectedLength {
		return ErrConflict
	}

	conversation.Messages = append(conversation.Messages, cloneMessages(messages)...)
	conversation.UpdatedAt = time.Now()
	return nil
}

func cloneMessages(messages []chat.Message) []chat.Message {
	cloned := slices.Clone(messages)
	for i := range cloned {
		if content := cloned[i].Content; content != nil {
			cloned[i].Content = new(*content)
		}
		cloned[i].ToolCalls = slices.Clone(cloned[i].ToolCalls)
	}
	return cloned
}
