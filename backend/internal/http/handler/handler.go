package handler

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/service"
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
	"go.uber.org/zap"
)

const maxBodyBytes = 64 << 10

type Handler struct {
	service      *service.Service
	cookieSecure bool
}

func New(svc *service.Service, cookieSecure bool) *Handler {
	return &Handler{
		service:      svc,
		cookieSecure: cookieSecure,
	}
}

type ErrorResponse struct {
	Error  string            `json:"error"`
	Code   apperr.Code       `json:"code"`
	Fields map[string]string `json:"fields,omitempty"`
}

func statusFromCode(code apperr.Code) int {
	switch code {
	case apperr.CodeValidation, apperr.CodeBadRequest:
		return http.StatusBadRequest
	case apperr.CodeUnauthorized:
		return http.StatusUnauthorized
	case apperr.CodeForbidden:
		return http.StatusForbidden
	case apperr.CodeNotFound:
		return http.StatusNotFound
	case apperr.CodeConflict:
		return http.StatusConflict
	case apperr.CodeUnavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}

	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		err = apperr.BadRequest(fmt.Sprintf("request body exceeds %d bytes", maxBytesErr.Limit))
	}

	code := apperr.CodeInternal
	msg := "internal error"
	var fields map[string]string

	if ae, ok := apperr.As(err); ok {
		code = ae.Code()
		msg = ae.Msg()
		fields = ae.Fields()
	}

	status := statusFromCode(code)
	reqID := middleware.GetReqID(r.Context())

	if apperr.IsClientFault(err) {
		zap.L().Info("request rejected",
			zap.String("request_id", reqID),
			zap.String("code", code.String()),
			zap.Error(err),
		)
	} else {
		zap.L().Error("request failed",
			zap.String("request_id", reqID),
			zap.String("code", code.String()),
			zap.Error(err),
		)
	}

	writeJSON(w, status, ErrorResponse{Error: msg, Code: code, Fields: fields})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)

	if payload == nil {
		return
	}
	if err := json.MarshalWrite(w, payload); err != nil {
		zap.L().Warn("failed to encode response", zap.Error(err))
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)

	if err := json.UnmarshalRead(r.Body, dst, json.RejectUnknownMembers(true)); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return err
		}
		return apperr.BadRequest(fmt.Sprintf("malformed JSON body: %v", err))
	}
	return nil
}
