package virtualcameralab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServerControlAuthAndLabHooksAreOptIn(t *testing.T) {
	manager, _ := managerFixture(t, nil)
	server, err := NewServer(manager, "control-token", false)
	if err != nil {
		t.Fatal(err)
	}
	handler := server.Handler()
	for _, path := range []string{"/v1/cameras"} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s returned %d", path, recorder.Code)
		}
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/lab/v1/cameras/TM-CAM-0005/fault", nil)
	request.Header.Set("Authorization", "Bearer control-token")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("disabled test hook returned %d", recorder.Code)
	}
	_, err = manager.Status("missing")
	if err == nil {
		t.Fatal("unknown camera accepted")
	}
}

func TestAuthenticatedAPICannotBypassRTSPPublisherContainment(t *testing.T) {
	manager, processes := managerFixture(t, func(context.Context, string) (bool, error) {
		t.Fatal("API must not reach publisher readiness while publishing is contained")
		return false, nil
	})
	manager.allowPublisher = false
	manager.config.RTSPBaseURL = "rtsp://synthetic-user:synthetic-password@mediamtx:8554"
	server, err := NewServer(manager, "control-token", false)
	if err != nil {
		t.Fatal(err)
	}
	handler := server.Handler()
	request := httptest.NewRequest(http.MethodPost, "/v1/cameras/TM-CAM-0005/commands", strings.NewReader(`{"command":"start_stream","request_id":"req-containment"}`))
	request.Header.Set("Authorization", "Bearer control-token")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("start command returned %d", recorder.Code)
	}
	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["success"] != false {
		t.Fatalf("contained start command succeeded: %s", recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), "synthetic-user") || strings.Contains(recorder.Body.String(), "synthetic-password") {
		t.Fatalf("command response disclosed configured URL credentials: %s", recorder.Body.String())
	}
	if processes.get("TM-CAM-0005") != nil {
		t.Fatal("authenticated API bypassed publisher containment")
	}

	request = httptest.NewRequest(http.MethodPost, "/v1/cameras/TM-CAM-0005/commands", strings.NewReader(`{"command":"get_capabilities","request_id":"req-capabilities"}`))
	request.Header.Set("Authorization", "Bearer control-token")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	response = nil
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	payload, ok := response["payload"].(map[string]any)
	if !ok || payload["streaming"] != false {
		t.Fatalf("capabilities still advertise streaming: %s", recorder.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/v1/cameras/TM-CAM-0005/capabilities", nil)
	request.Header.Set("Authorization", "Bearer control-token")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("REST capabilities returned %d", recorder.Code)
	}
	var restCapabilities struct {
		Features []struct {
			Feature string `json:"feature"`
			Device  string `json:"device"`
			Read    string `json:"read"`
		} `json:"features"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &restCapabilities); err != nil {
		t.Fatal(err)
	}
	for _, feature := range restCapabilities.Features {
		if feature.Feature == "MEDIA" {
			if feature.Device != "UNSUPPORTED" || feature.Read != "UNSUPPORTED" {
				t.Fatalf("REST capabilities still advertise media support: %+v", feature)
			}
			return
		}
	}
	t.Fatalf("REST capabilities omitted MEDIA feature: %s", recorder.Body.String())
}

func TestServerCommandLifecycleAndIndependentStatus(t *testing.T) {
	manager, _ := managerFixture(t, nil)
	server, err := NewServer(manager, "control-token", true)
	if err != nil {
		t.Fatal(err)
	}
	handler := server.Handler()
	command := func(id, cmd string) map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		body, _ := json.Marshal(map[string]string{"command": cmd, "request_id": "req-1"})
		req := httptest.NewRequest(http.MethodPost, "/v1/cameras/"+id+"/commands", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer control-token")
		handler.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("command %s: %d %s", cmd, rec.Code, rec.Body.String())
		}
		var result map[string]any
		if json.Unmarshal(rec.Body.Bytes(), &result) != nil {
			t.Fatal("invalid response")
		}
		return result
	}
	result := command("TM-CAM-0005", "start_stream")
	if result["success"] != true {
		t.Fatalf("start failed: %+v", result)
	}
	command("TM-CAM-0006", "start_stream")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/lab/v1/cameras/TM-CAM-0005/fault", strings.NewReader(`{"action":"offline"}`))
	req.Header.Set("Authorization", "Bearer control-token")
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("offline hook: %d %s", rec.Code, rec.Body.String())
	}
	status, _ := manager.Status("TM-CAM-0005")
	other, _ := manager.Status("TM-CAM-0006")
	if status.State != "offline" || other.StreamState != "STREAMING" {
		t.Fatalf("fault crossed camera boundary: %+v %+v", status, other)
	}
	if _, err = manager.SetFault("TM-CAM-0005", "online"); err != nil {
		t.Fatal(err)
	}
	if _, err = manager.Start(context.Background(), "TM-CAM-0005"); err != nil {
		t.Fatal(err)
	}
}
