package main

import (
	"context"
	"errors"
	"go/parser"
	"go/token"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"isp_management_abstraction/internal/camera/connectivity"
	"isp_management_abstraction/internal/config"
)

func TestCameraEntrypointDoesNotImportISPAdapters(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("main.go"), nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range file.Imports {
		path := strings.Trim(item.Path.Value, `"`)
		if strings.HasPrefix(path, "isp_management_abstraction/internal/adapters/") && !strings.Contains(path, "/adapters/onvif") && !strings.Contains(path, "/adapters/virtualcameralab") {
			t.Errorf("camera platform imports ISP adapter %q", path)
		}
	}
}

func TestServeCameraStartsAuthenticatedCallbackBeforeOpeningAPI(t *testing.T) {
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := reserved.Addr().String()
	if err := reserved.Close(); err != nil {
		t.Fatal(err)
	}
	var ready atomic.Bool
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/media/authorize" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	server := &http.Server{Addr: address, Handler: startupGateHandler{next: api, ready: &ready}}
	transport := &http.Transport{DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Timeout: time.Second, Transport: transport}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	startupComplete := make(chan struct{})
	go func() {
		done <- serveCamera(ctx, server, nil, cameraconnectivity.ListenerConfig{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), config.Config{HTTPAddress: address}, func() error {
			callback, err := client.Post("http://"+address+"/internal/media/authorize", "application/json", nil)
			if err != nil {
				return err
			}
			_, _ = io.Copy(io.Discard, callback.Body)
			callback.Body.Close()
			if callback.StatusCode != http.StatusNoContent {
				return errors.New("MediaMTX callback was not served during recovery")
			}
			protected, err := client.Get("http://" + address + "/api/v1/cameras")
			if err != nil {
				return err
			}
			_, _ = io.Copy(io.Discard, protected.Body)
			protected.Body.Close()
			if protected.StatusCode != http.StatusServiceUnavailable {
				return errors.New("camera API opened before recovery completed")
			}
			ready.Store(true)
			close(startupComplete)
			return nil
		})
	}()
	select {
	case <-startupComplete:
	case err := <-done:
		cancel()
		t.Fatalf("serveCamera startup callback failed: %v", err)
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("serveCamera did not run startup recovery")
	}
	response, err := client.Get("http://" + address + "/api/v1/cameras")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		cancel()
		t.Fatalf("camera API did not open after recovery: HTTP %d", response.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serveCamera shutdown failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("serveCamera did not stop after context cancellation")
	}
}

func TestStartupGateAllowsOnlyMediaCallbackUntilRecoveryCompletes(t *testing.T) {
	var ready atomic.Bool
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	gate := startupGateHandler{next: next, ready: &ready}
	for _, path := range []string{"/api/v1/cameras", "/readyz"} {
		response := httptest.NewRecorder()
		gate.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusServiceUnavailable {
			t.Fatalf("startup gate allowed %s before recovery: HTTP %d", path, response.Code)
		}
	}
	callback := httptest.NewRecorder()
	gate.ServeHTTP(callback, httptest.NewRequest(http.MethodPost, "/internal/media/authorize", nil))
	if callback.Code != http.StatusNoContent {
		t.Fatalf("startup gate blocked MediaMTX API authentication callback: HTTP %d", callback.Code)
	}
	ready.Store(true)
	response := httptest.NewRecorder()
	gate.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/cameras", nil))
	if response.Code != http.StatusNoContent {
		t.Fatalf("startup gate did not open after recovery: HTTP %d", response.Code)
	}
}
