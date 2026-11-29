package openaicompatible

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	gatewayerrors "ai_gateway/internal/errors"
)

type upstreamError struct {
	Message string          `json:"message"`
	Code    json.RawMessage `json:"code"`
}

func (e upstreamError) code() string {
	var code string
	if err := json.Unmarshal(e.Code, &code); err == nil && code != "" {
		return code
	}
	return "upstream_error"
}

func readProviderError(resp *http.Response) error {
	var body struct {
		Error upstreamError `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || body.Error.Message == "" {
		body.Error.Message = fmt.Sprintf("provider returned HTTP %d", resp.StatusCode)
	}
	return mapProviderError(resp.StatusCode, body.Error.Message, body.Error.code())
}

func mapProviderRequestError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return mapProviderError(http.StatusGatewayTimeout, "Provider request timeout", "provider_timeout")
	default:
		return mapProviderError(http.StatusBadGateway, "Provider request failed", "provider_unavailable")
	}
}

func mapProviderError(status int, message string, code string) error {
	var kind gatewayerrors.Code
	switch status {
	case http.StatusUnauthorized:
		kind = gatewayerrors.CodeAuthentication
	case http.StatusForbidden:
		kind = gatewayerrors.CodePermissionDenied
	case http.StatusNotFound:
		kind = gatewayerrors.CodeNotFound
	case http.StatusTooManyRequests:
		kind = gatewayerrors.CodeRateLimit
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		status = http.StatusGatewayTimeout
		kind = gatewayerrors.CodeProviderTimeout
	default:
		status = http.StatusBadGateway
		kind = gatewayerrors.CodeProviderError
	}
	return &gatewayerrors.Error{HTTPStatus: status, Message: message, Type: kind, Code: code}
}
