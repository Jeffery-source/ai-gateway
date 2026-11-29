package conversation

import (
	"errors"
	"time"

	"ai_gateway/internal/chat"
)

var (
	ErrNotFound = errors.New("conversation not found")
	ErrConflict = errors.New("conversation changed while generating a reply")
)

type Conversation struct {
	ID        string
	Model     string
	Messages  []chat.Message
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Store interface {
	Create(model string) (*Conversation, error)
	Get(id string) (*Conversation, error)
	AppendMessages(id string, expectedLength int, messages []chat.Message) error
}
