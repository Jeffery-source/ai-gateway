package service

import (
	"context"
	"slices"

	"ai_gateway/internal/chat"
	"ai_gateway/internal/modelrouter"
	"ai_gateway/internal/provider"
)

type ChatService struct {
	router              *modelrouter.Router
	conversationService *ConversationService
}

func NewChatService(router *modelrouter.Router, conversationService *ConversationService) *ChatService {
	return &ChatService{
		router:              router,
		conversationService: conversationService,
	}
}

func (s *ChatService) Chat(ctx context.Context, req *chat.ChatCompletionRequest) (*chat.ChatCompletionResponse, error) {
	p, providerReq, err := s.prepareRequest(req)
	if err != nil {
		return nil, err
	}

	historyLength := len(providerReq.Messages) - len(req.Messages)
	response, err := p.Chat(ctx, &providerReq)
	if err != nil {
		return nil, err
	}
	if req.ConversationID != "" {
		var reply *chat.Message
		if len(response.Choices) > 0 {
			reply = &response.Choices[0].Message
		}
		if err := s.saveTurn(ctx, req, historyLength, reply); err != nil {
			return nil, err
		}
	}
	return response, nil
}

func (s *ChatService) ChatStream(ctx context.Context, req *chat.ChatCompletionRequest, writer provider.StreamWriter) error {
	p, providerReq, err := s.prepareRequest(req)
	if err != nil {
		return err
	}
	if req.ConversationID == "" {
		return p.ChatStream(ctx, &providerReq, writer)
	}

	historyLength := len(providerReq.Messages) - len(req.Messages)
	var reply streamedMessage
	err = p.ChatStream(ctx, &providerReq, func(chunk *chat.ChatCompletionChunk) error {
		for _, choice := range chunk.Choices {
			reply.add(choice)
		}
		return writer(chunk)
	})
	if err != nil {
		return err
	}
	return s.saveTurn(ctx, req, historyLength, reply.message())
}

func (s *ChatService) prepareRequest(req *chat.ChatCompletionRequest) (provider.ModelProvider, chat.ChatCompletionRequest, error) {
	p, model, err := s.router.Resolve(req.Model)
	if err != nil {
		return nil, chat.ChatCompletionRequest{}, err
	}

	providerReq := *req
	providerReq.Model = model
	if req.ConversationID != "" {
		history, err := s.conversationService.Get(req.ConversationID)
		if err != nil {
			return nil, chat.ChatCompletionRequest{}, err
		}
		providerReq.Messages = slices.Concat(history.Messages, req.Messages)
	}
	return p, providerReq, nil
}

func (s *ChatService) saveTurn(ctx context.Context, req *chat.ChatCompletionRequest, historyLength int, reply *chat.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	messages := req.Messages
	if reply != nil {
		messages = make([]chat.Message, 0, len(req.Messages)+1)
		messages = append(messages, req.Messages...)
		messages = append(messages, *reply)
	}
	return s.conversationService.appendMessages(req.ConversationID, historyLength, messages)
}
