package handler

import (
	"encoding/json"
	"net/http"

	"ai_gateway/internal/chat"
	"ai_gateway/internal/errors"
	"ai_gateway/internal/service"
)

type ChatHandler struct {
	chatService *service.ChatService
}

func NewChatHandler(chatService *service.ChatService) *ChatHandler {
	return &ChatHandler{
		chatService: chatService,
	}
}

func (h *ChatHandler) ChatCompletions(
	w http.ResponseWriter,
	r *http.Request,
) {

	if r.Method != http.MethodPost {
		WriteError(w, &errors.Error{
			HTTPStatus: http.StatusMethodNotAllowed,
			Message:    "Method Not Allowed",
			Type:       errors.CodeInvalidRequest,
			Code:       "method_not_allowed",
		})
		return
	}

	var req chat.ChatCompletionRequest

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteError(w, &errors.Error{
			HTTPStatus: http.StatusBadRequest,
			Message:    "Invalid JSON",
			Type:       errors.CodeInvalidRequest,
			Code:       "invalid_json",
		})
		return
	}

	if req.Model == "" {
		WriteError(w, &errors.Error{
			HTTPStatus: http.StatusBadRequest,
			Message:    "model is required",
			Type:       errors.CodeInvalidRequest,
			Code:       "missing_model",
		})
		return
	}

	if len(req.Messages) == 0 {
		WriteError(w, &errors.Error{
			HTTPStatus: http.StatusBadRequest,
			Message:    "messages is required",
			Type:       errors.CodeInvalidRequest,
			Code:       "missing_messages",
		})
		return
	}

	if req.Stream {
		h.handleStream(
			w,
			r,
			&req,
		)
		return
	}

	response, err := h.chatService.Chat(
		r.Context(),
		&req,
	)

	if err != nil {
		WriteError(w, err)
		return
	}

	w.Header().Set(
		"Content-Type",
		"application/json",
	)

	if err := json.NewEncoder(w).Encode(response); err != nil {
		return
	}
}

func writeSSE(w http.ResponseWriter, data []byte) error {
	frame := make([]byte, 0, len(data)+8)
	frame = append(frame, "data: "...)
	frame = append(frame, data...)
	frame = append(frame, '\n', '\n')
	if _, err := w.Write(frame); err != nil {
		return err
	}
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	return nil
}

func setStreamHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
}

func (h *ChatHandler) handleStream(w http.ResponseWriter, r *http.Request, req *chat.ChatCompletionRequest) {
	started := false
	var writeErr error
	err := h.chatService.ChatStream(r.Context(), req, func(chunk *chat.ChatCompletionChunk) error {
		data, err := json.Marshal(chunk)
		if err != nil {
			return err
		}
		if !started {
			setStreamHeaders(w)
			started = true
		}
		writeErr = writeSSE(w, data)
		return writeErr
	})

	if r.Context().Err() != nil || writeErr != nil {
		return
	}
	if err != nil {
		if !started {
			WriteError(w, err)
			return
		}
		_, response := errorDetails(err)
		data, _ := json.Marshal(response)
		_ = writeSSE(w, data)
		return
	}
	if !started {
		setStreamHeaders(w)
	}
	_ = writeSSE(w, []byte("[DONE]"))
}
