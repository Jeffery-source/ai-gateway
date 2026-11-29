package service

import (
	"maps"
	"slices"
	"strings"

	"ai_gateway/internal/chat"
	"ai_gateway/internal/utils"
)

type streamedMessage struct {
	seen      bool
	index     int
	role      string
	content   strings.Builder
	reasoning strings.Builder
	toolCalls map[int]*streamedToolCall
}

type streamedToolCall struct {
	id        string
	kind      string
	name      strings.Builder
	arguments strings.Builder
}

func (m *streamedMessage) add(choice chat.ChunkChoice) {
	if !m.seen {
		m.seen = true
		m.index = choice.Index
		m.role = "assistant"
	}
	if choice.Index != m.index {
		return
	}

	delta := choice.Delta
	if delta.Role != "" {
		m.role = delta.Role
	}
	m.content.WriteString(delta.Content)
	m.reasoning.WriteString(delta.Reasoning)
	for _, fragment := range delta.ToolCalls {
		if m.toolCalls == nil {
			m.toolCalls = make(map[int]*streamedToolCall)
		}
		call := m.toolCalls[fragment.Index]
		if call == nil {
			call = &streamedToolCall{}
			m.toolCalls[fragment.Index] = call
		}
		if fragment.ID != "" {
			call.id = fragment.ID
		}
		if fragment.Type != "" {
			call.kind = fragment.Type
		}
		call.name.WriteString(fragment.Function.Name)
		call.arguments.WriteString(fragment.Function.Arguments)
	}
}

func (m *streamedMessage) message() *chat.Message {
	if !m.seen {
		return nil
	}
	message := &chat.Message{
		Role:      m.role,
		Reasoning: m.reasoning.String(),
	}
	if m.content.Len() > 0 || len(m.toolCalls) == 0 {
		message.Content = utils.StringPtr(m.content.String())
	}
	for _, index := range slices.Sorted(maps.Keys(m.toolCalls)) {
		call := m.toolCalls[index]
		message.ToolCalls = append(message.ToolCalls, chat.ToolCall{
			ID:   call.id,
			Type: call.kind,
			Function: chat.FunctionCall{
				Name:      call.name.String(),
				Arguments: call.arguments.String(),
			},
		})
	}
	return message
}
