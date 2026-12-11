package cameratalkback

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pion/webrtc/v4"
)

func TestDeleteResourceStatusHandling(t *testing.T) {
	for _, test := range []struct {
		name       string
		statusCode int
		wantErr    string
	}{
		{name: "no content", statusCode: http.StatusNoContent},
		{name: "already absent", statusCode: http.StatusNotFound},
		{name: "forbidden", statusCode: http.StatusForbidden, wantErr: "HTTP 403"},
		{name: "server error", statusCode: http.StatusInternalServerError, wantErr: "HTTP 500"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.statusCode)
			}))
			defer server.Close()

			err := deleteResource(context.Background(), Config{Username: "publisher", Password: "secret"}, server.URL)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("deleteResource() error = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("deleteResource() error = %v, want error containing %q", err, test.wantErr)
			}
		})
	}
}

func TestFailedNegotiationReportsSessionCleanupError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	cause := errors.New("negotiation failed")
	err := cleanupFailedNegotiation(Config{Username: "publisher", Password: "secret"}, server.URL, nil, cause)
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("cleanup error=%v, want original cause and HTTP 500", err)
	}
}

func TestMalformedSDPResponseStillDeletesWHIPResource(t *testing.T) {
	var deleted atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deleted.Store(true)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Location", "/whip/session-1")
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("not SDP"))
	}))
	defer server.Close()

	config := Config{CameraID: "TM-CAM-LAB", Path: "lab/TM-CAM-LAB", BaseURL: server.URL, Username: "publisher", Password: "secret", ReaderUsername: "reader", ReaderPassword: "secret"}
	_, location, err := exchangeSDP(context.Background(), config, http.MethodPost, server.URL+"/whip", webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: "v=0"})
	if err == nil || !strings.Contains(err.Error(), "not SDP") {
		t.Fatalf("exchangeSDP() error = %v, want invalid SDP error", err)
	}
	if location != server.URL+"/whip/session-1" {
		t.Fatalf("exchangeSDP() location = %q, want resolved session URL", location)
	}
	if cleanupErr := deleteResource(context.Background(), config, location); cleanupErr != nil {
		t.Fatalf("deleteResource() error = %v", cleanupErr)
	}
	if !deleted.Load() {
		t.Fatal("successful WHIP response resource was not deleted after SDP parsing failed")
	}
}

func TestDeleteResourceReportsNetworkFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	location := server.URL
	server.Close()

	err := deleteResource(context.Background(), Config{Username: "publisher", Password: "secret"}, location)
	if err == nil {
		t.Fatal("deleteResource() error = nil, want network error")
	}
}
