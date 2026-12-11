package cameraconnectivity

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// RegisterLabRoutes exposes a local operator/test boundary, never a production
// subscriber API. The handler is mounted only in development deployments and
// requires a separate bearer token on every request.
func RegisterLabRoutes(mux *http.ServeMux, environment, token string, server *Server) error {
	if mux == nil || server == nil || environment != "development" || len(token) < 24 {
		return errors.New("camera device lab routes require development mode, a server, and a strong operator token")
	}
	mux.HandleFunc("GET /internal/lab/cameras/{cameraID}/status", func(w http.ResponseWriter, r *http.Request) {
		if !authorizedLabRequest(w, r, token) {
			return
		}
		status, err := server.Status(r.Context(), r.PathValue("cameraID"))
		if err != nil {
			http.Error(w, "camera device is unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(status)
	})
	mux.HandleFunc("POST /internal/lab/cameras/{cameraID}/commands", func(w http.ResponseWriter, r *http.Request) {
		if !authorizedLabRequest(w, r, token) {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2048)
		var request struct {
			Command   string `json:"command"`
			RequestID string `json:"request_id,omitempty"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&request) != nil {
			http.Error(w, "invalid camera command request", http.StatusBadRequest)
			return
		}
		var extra any
		if decoder.Decode(&extra) != io.EOF || !supportedCommand(request.Command) {
			http.Error(w, "invalid or unsupported camera command", http.StatusBadRequest)
			return
		}
		result, err := server.Command(r.Context(), r.PathValue("cameraID"), request.Command, request.RequestID)
		if err != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(err, ErrForbidden) {
				status = http.StatusForbidden
			} else if strings.Contains(err.Error(), "invalid camera command request ID") {
				status = http.StatusBadRequest
			} else if errors.Is(err, context.DeadlineExceeded) {
				status = http.StatusGatewayTimeout
			}
			http.Error(w, "camera command could not be completed", status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(result)
	})
	return nil
}

func authorizedLabRequest(w http.ResponseWriter, r *http.Request, token string) bool {
	if r.Header.Get("Origin") != "" {
		http.Error(w, "browser origins are not accepted", http.StatusForbidden)
		return false
	}
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if len(got) != len(token) || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	return true
}
