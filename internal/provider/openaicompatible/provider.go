package openaicompatible

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"ai_gateway/internal/chat"
	"ai_gateway/internal/provider"
)

var _ provider.ModelProvider = (*Provider)(nil)

type Provider struct {
	client *Client
}

type chatRequest struct {
	Model       string         `json:"model"`
	Messages    []chat.Message `json:"messages"`
	Stream      bool           `json:"stream"`
	Temperature *float64       `json:"temperature,omitempty"`
	Tools       []chat.Tool    `json:"tools,omitempty"`
	ToolChoice  interface{}    `json:"tool_choice,omitempty"`
}

func NewProvider(apiKey string, baseURL string) *Provider {
	return &Provider{client: NewClient(apiKey, baseURL)}
}

func (p *Provider) request(ctx context.Context, req *chat.ChatCompletionRequest, stream bool) (*http.Response, error) {
	body, err := json.Marshal(chatRequest{
		Model:       req.Model,
		Messages:    req.Messages,
		Stream:      stream,
		Temperature: req.Temperature,
		Tools:       req.Tools,
		ToolChoice:  req.ToolChoice,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal provider request: %w", err)
	}

	resp, err := p.client.do(ctx, body, stream)
	if err != nil {
		return nil, mapProviderRequestError(err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		return nil, readProviderError(resp)
	}
	return resp, nil
}

func (p *Provider) Chat(ctx context.Context, req *chat.ChatCompletionRequest) (*chat.ChatCompletionResponse, error) {
	resp, err := p.request(ctx, req, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result chat.ChatCompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		if ctx.Err() != nil {
			return nil, mapProviderRequestError(ctx.Err())
		}
		return nil, mapProviderError(http.StatusBadGateway, "Invalid provider response", "invalid_provider_response")
	}
	if len(result.Choices) == 0 {
		return nil, mapProviderError(http.StatusBadGateway, "Provider response contains no choices", "invalid_provider_response")
	}

	result.Object = "chat.completion"
	result.Created = time.Now().Unix()
	result.Choices = result.Choices[:1]
	return &result, nil
}

func (p *Provider) ChatStream(ctx context.Context, req *chat.ChatCompletionRequest, writer provider.StreamWriter) error {
	resp, err := p.request(ctx, req, true)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return readSSE(ctx, resp.Body, req.Model, writer)
}

func readSSE(ctx context.Context, body io.Reader, model string, writer provider.StreamWriter) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	finished := false
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return mapProviderRequestError(err)
		}

		data, ok := bytes.CutPrefix(scanner.Bytes(), []byte("data:"))
		if !ok {
			continue
		}
		data = bytes.TrimSpace(data)
		if len(data) == 0 {
			continue
		}
		if string(data) == "[DONE]" {
			return nil
		}

		var event struct {
			chat.ChatCompletionChunk
			Error *upstreamError `json:"error"`
		}
		if err := json.Unmarshal(data, &event); err != nil {
			return mapProviderError(http.StatusBadGateway, "Invalid provider stream event", "invalid_provider_response")
		}
		if event.Error != nil {
			message := event.Error.Message
			if message == "" {
				message = "Provider stream failed"
			}
			return mapProviderError(http.StatusBadGateway, message, event.Error.code())
		}

		chunk := &event.ChatCompletionChunk
		chunk.Object = "chat.completion.chunk"
		chunk.Model = model
		if chunk.Choices == nil {
			chunk.Choices = []chat.ChunkChoice{}
		}
		for _, choice := range chunk.Choices {
			if choice.FinishReason != nil && *choice.FinishReason != "" {
				finished = true
			}
		}
		if err := writer(chunk); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return mapProviderRequestError(err)
	}
	if scanner.Err() != nil {
		return mapProviderError(http.StatusBadGateway, "Could not read provider stream", "provider_stream_read_failed")
	}
	if !finished {
		return mapProviderError(http.StatusBadGateway, "Provider stream ended before completion", "provider_stream_incomplete")
	}
	return nil
}
