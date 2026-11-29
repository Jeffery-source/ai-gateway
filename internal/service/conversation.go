package service

import (
	"errors"
	"fmt"
	"net/http"

	"ai_gateway/internal/chat"
	"ai_gateway/internal/conversation"
	gatewayerrors "ai_gateway/internal/errors"
)

type ConversationService struct {
	store conversation.Store
}

func NewConversationService(store conversation.Store) *ConversationService {
	return &ConversationService{store: store}
}

func (s *ConversationService) Create(model string) (*conversation.Conversation, error) {
	if model == "" {
		return nil, fmt.Errorf("model is required")
	}
	return s.store.Create(model)
}

func (s *ConversationService) Get(id string) (*conversation.Conversation, error) {
	if id == "" {
		return nil, fmt.Errorf("conversation id is required")
	}

	result, err := s.store.Get(id)
	return result, mapConversationError(err)
}

func (s *ConversationService) appendMessages(id string, expectedLength int, messages []chat.Message) error {
	for _, message := range messages {
		if message.Role == "" {
			return fmt.Errorf("message role is required")
		}
	}
	return mapConversationError(s.store.AppendMessages(id, expectedLength, messages))
}

func mapConversationError(err error) error {
	switch {
	case errors.Is(err, conversation.ErrNotFound):
		return &gatewayerrors.Error{
			HTTPStatus: http.StatusNotFound,
			Message:    err.Error(),
			Type:       gatewayerrors.CodeNotFound,
			Code:       "conversation_not_found",
		}
	case errors.Is(err, conversation.ErrConflict):
		return &gatewayerrors.Error{
			HTTPStatus: http.StatusConflict,
			Message:    err.Error(),
			Type:       gatewayerrors.CodeConflict,
			Code:       "conversation_conflict",
		}
	default:
		return err
	}
}
