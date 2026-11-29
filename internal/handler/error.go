package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	gatewayerrors "ai_gateway/internal/errors"
)

func errorDetails(err error) (int, gatewayerrors.Response) {
	var gatewayErr *gatewayerrors.Error
	if !errors.As(err, &gatewayErr) {
		gatewayErr = &gatewayerrors.Error{
			HTTPStatus: http.StatusInternalServerError,
			Message:    "Internal Server Error",
			Type:       gatewayerrors.CodeInternalError,
			Code:       "internal_error",
		}
	}
	return gatewayErr.HTTPStatus, gatewayerrors.Response{
		Error: gatewayerrors.ErrorBody{
			Message: gatewayErr.Message,
			Type:    gatewayErr.Type,
			Code:    gatewayErr.Code,
		},
	}
}

func WriteError(w http.ResponseWriter, err error) {
	status, response := errorDetails(err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response)
}
