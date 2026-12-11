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
