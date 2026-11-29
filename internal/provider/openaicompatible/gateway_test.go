package openaicompatible

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"ai_gateway/internal/chat"
	"ai_gateway/internal/conversation"
	"ai_gateway/internal/middleware"
	"ai_gateway/internal/modelrouter"
	"ai_gateway/internal/router"
	"ai_gateway/internal/service"
	"ai_gateway/internal/utils"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func newTestGateway(upstream roundTripFunc) (http.Handler, *service.ConversationService) {
	backend := NewProvider("provider-key", "http://provider.test/v1/")
	backend.client.client.Transport = upstream
	models := modelrouter.New()
	models.Register("test-provider", backend)
	models.RegisterModel("test-model", modelrouter.ModelRoute{Provider: "test-provider", Model: "provider-model"})

	conversations := service.NewConversationService(conversation.NewMemoryStore())
	gateway := router.New(service.NewChatService(models, conversations), conversations, middleware.NewAPIKeyAuth("gateway-key"))
	return gateway, conversations
}

func chatThroughGateway(t *testing.T, gateway http.Handler, req chat.ChatCompletionRequest) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(string(body)))
	request.Header.Set("Authorization", "Bearer gateway-key")
	response := httptest.NewRecorder()
	gateway.ServeHTTP(response, request)
	return response
}

func upstreamResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func TestGatewayReplaysToolConversation(t *testing.T) {
	const jsonReply = `{"choices":[{"message":{"role":"assistant","content":null,"reasoning":"look up","tool_calls":[{"id":"call_a","type":"function","function":{"name":"lookup","arguments":"{\"a\":1}"}},{"id":"call_b","type":"function","function":{"name":"other","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`
	const streamReply = `data: {"choices":[{"index":0,"delta":{"role":"assistant","reasoning":"look ","tool_calls":[{"index":1,"id":"call_b","type":"function","function":{"name":"other","arguments":"{"}},{"index":0,"id":"call_a","type":"function","function":{"name":"lookup","arguments":"{\"a\":"}}]}}]}

data: {"choices":[{"index":0,"delta":{"reasoning":"up","tool_calls":[{"index":0,"function":{"arguments":"1}"}},{"index":1,"function":{"arguments":"}"}}]}}]}

data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}

data: [DONE]

`
	expected := chat.Message{
		Role:      "assistant",
		Reasoning: "look up",
		ToolCalls: []chat.ToolCall{
			{ID: "call_a", Type: "function", Function: chat.FunctionCall{Name: "lookup", Arguments: `{"a":1}`}},
			{ID: "call_b", Type: "function", Function: chat.FunctionCall{Name: "other", Arguments: "{}"}},
		},
	}
	toolResult := chat.Message{Role: "tool", Name: "lookup", ToolCallID: "call_a", Content: utils.StringPtr("result")}

	for _, tc := range []struct {
		name   string
		stream bool
		reply  string
	}{
		{name: "non-streaming", reply: jsonReply},
		{name: "streaming", stream: true, reply: streamReply},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			gateway, conversations := newTestGateway(func(request *http.Request) (*http.Response, error) {
				calls++
				var sent chatRequest
				if err := json.NewDecoder(request.Body).Decode(&sent); err != nil {
					t.Fatal(err)
				}
				if request.URL.Path != "/v1/chat/completions" || sent.Model != "provider-model" {
					t.Fatalf("unexpected upstream route: %s for %s", request.URL.Path, sent.Model)
				}
				if calls == 1 {
					if sent.Stream != tc.stream || len(sent.Tools) != 1 || sent.ToolChoice != "auto" {
						t.Fatalf("unexpected first upstream request: %+v", sent)
					}
					return upstreamResponse(http.StatusOK, tc.reply), nil
				}
				if len(sent.Messages) != 4 || !reflect.DeepEqual(sent.Messages[1], expected) || !reflect.DeepEqual(sent.Messages[2], toolResult) {
					t.Fatalf("tool call or result was lost: %+v", sent.Messages)
				}
				return upstreamResponse(http.StatusOK, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`), nil
			})

			conv, err := conversations.Create("test-model")
			if err != nil {
				t.Fatal(err)
			}
			first := chatThroughGateway(t, gateway, chat.ChatCompletionRequest{
				Model:          "test-model",
				ConversationID: conv.ID,
				Stream:         tc.stream,
				Messages:       []chat.Message{{Role: "user", Content: utils.StringPtr("lookup")}},
				Tools:          []chat.Tool{{Type: "function", Function: chat.FunctionTool{Name: "lookup"}}},
				ToolChoice:     "auto",
			})
			if first.Code != http.StatusOK || (tc.stream && (!first.Flushed || !strings.HasSuffix(first.Body.String(), "data: [DONE]\n\n"))) {
				t.Fatalf("first chat returned %d: %s", first.Code, first.Body)
			}

			next := chatThroughGateway(t, gateway, chat.ChatCompletionRequest{
				Model:          "test-model",
				ConversationID: conv.ID,
				Messages:       []chat.Message{toolResult, {Role: "tool", ToolCallID: "call_b", Content: utils.StringPtr("other result")}},
			})
			if next.Code != http.StatusOK || calls != 2 {
				t.Fatalf("tool result returned %d after %d calls: %s", next.Code, calls, next.Body)
			}
			history, err := conversations.Get(conv.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(history.Messages) != 5 || !reflect.DeepEqual(history.Messages[2], toolResult) {
				t.Fatalf("unexpected conversation history: %+v", history.Messages)
			}
		})
	}
}

func TestGatewayStreamingFailures(t *testing.T) {
	const chunk = "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n"
	for _, tc := range []struct {
		name           string
		model          string
		upstreamStatus int
		upstreamBody   string
		upstreamErr    error
		wantStatus     int
		wantCode       string
		started        bool
	}{
		{name: "unknown model", model: "unknown", wantStatus: 400, wantCode: "model_not_supported"},
		{name: "rate limit", upstreamStatus: 429, upstreamBody: "<html>busy</html>", wantStatus: 429, wantCode: "upstream_error"},
		{name: "transport failure", upstreamErr: errors.New("upstream disconnected"), wantStatus: 502, wantCode: "provider_unavailable"},
		{name: "timeout", upstreamErr: context.DeadlineExceeded, wantStatus: 504, wantCode: "provider_timeout"},
		{name: "empty stream", upstreamStatus: 200, wantStatus: 502, wantCode: "provider_stream_incomplete"},
		{name: "truncated stream", upstreamStatus: 200, upstreamBody: chunk, wantStatus: 200, wantCode: "provider_stream_incomplete", started: true},
		{name: "error event", upstreamStatus: 200, upstreamBody: chunk + "data: {\"error\":{\"message\":\"broken\",\"code\":\"upstream_broken\"}}\n\n", wantStatus: 200, wantCode: "upstream_broken", started: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gateway, conversations := newTestGateway(func(*http.Request) (*http.Response, error) {
				if tc.upstreamErr != nil {
					return nil, tc.upstreamErr
				}
				if tc.upstreamStatus == 0 {
					t.Fatal("unexpected upstream request")
				}
				return upstreamResponse(tc.upstreamStatus, tc.upstreamBody), nil
			})
			conv, err := conversations.Create("test-model")
			if err != nil {
				t.Fatal(err)
			}
			model := tc.model
			if model == "" {
				model = "test-model"
			}

			response := chatThroughGateway(t, gateway, chat.ChatCompletionRequest{
				Model: model, ConversationID: conv.ID, Stream: true,
				Messages: []chat.Message{{Role: "user", Content: utils.StringPtr("hello")}},
			})
			data := response.Body.String()
			if response.Code != tc.wantStatus || !strings.Contains(data, `"code":"`+tc.wantCode+`"`) || strings.Contains(data, "[DONE]") {
				t.Fatalf("unexpected response: %d %s", response.Code, data)
			}
			contentType := "application/json"
			if tc.started {
				contentType = "text/event-stream"
				if !strings.Contains(data, "data: {\"error\":") || !strings.Contains(data, "partial") {
					t.Fatalf("expected streamed chunk and SSE error: %s", data)
				}
			}
			if got := response.Header().Get("Content-Type"); got != contentType {
				t.Fatalf("Content-Type = %q, want %q", got, contentType)
			}
			history, err := conversations.Get(conv.ID)
			if err != nil || len(history.Messages) != 0 {
				t.Fatalf("failed turn modified conversation: %+v, error: %v", history, err)
			}
		})
	}
}
