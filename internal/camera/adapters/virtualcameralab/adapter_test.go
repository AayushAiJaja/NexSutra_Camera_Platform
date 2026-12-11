package virtualcameralab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"isp_management_abstraction/internal/domain"
)

func TestAdapterNormalizesStableIndependentCameraInventory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer lab-token" {
			http.Error(w, "no", 401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/cameras":
			_, _ = w.Write([]byte(`{"records":[{"source_camera_id":"TM-CAM-0005","label":"Lab camera","vendor":"NexSutra Lab","product":"Model A","connected":true,"source_profile_ref":"camprof_001","profile_label":"main","codec":"H264","pixel_width":640,"pixel_height":360,"frames_per_second":15,"publisher_path":"path-001"}]}`))
		case "/v1/cameras/TM-CAM-0005/profiles":
			_, _ = w.Write([]byte(`{"profiles":[{"profile_ref":"camprof_001","profile_label":"main","codec":"H264","pixel_width":640,"pixel_height":360,"frames_per_second":15}]}`))
		case "/v1/cameras/TM-CAM-0005/capabilities":
			_, _ = w.Write([]byte(`{"camera_ref":"TM-CAM-0005","features":[{"feature":"DEVICE_MANAGEMENT","device":"SUPPORTED","read":"SUPPORTED"},{"feature":"MEDIA","device":"SUPPORTED","read":"SUPPORTED"},{"feature":"PTZ","device":"UNSUPPORTED","read":"UNSUPPORTED"}]}`))
		case "/v1/cameras/TM-CAM-0005/status":
			_, _ = w.Write([]byte(`{"camera_id":"TM-CAM-0005","state":"online","streaming":false,"stream_state":"STOPPED","updated_at":"2026-10-09T17:00:00Z"}`))
		case "/v1/cameras/TM-CAM-0005/commands":
			_, _ = w.Write([]byte(`{"version":1,"type":"command_response","camera_id":"TM-CAM-0005","success":true,"payload":{"stream_state":"STREAMING"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	source := domain.SourceSystem{ID: "vcam_test", Name: "Virtual Camera Test", Type: domain.SourceCamera, Deployment: "development"}
	adapter, err := New(server.URL, "lab-token", source, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	items, err := adapter.ListCameras(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("list: %v %v", items, err)
	}
	camera := items[0]
	if camera.ID != "TM-CAM-0005" || camera.Manufacturer != "NexSutra Lab" || camera.Status.ManagementState != domain.CameraManagementAvailable || camera.Sources[0].SourceSystemID != "vcam_test" {
		t.Fatalf("unexpected canonical camera: %+v", camera)
	}
	profiles, err := adapter.ReadCameraProfiles(context.Background(), camera.ID)
	if err != nil || len(profiles) != 1 || profiles[0].VideoEncoding != "H264" {
		t.Fatalf("profile normalization: %+v %v", profiles, err)
	}
	caps, err := adapter.ReadCameraCapabilities(context.Background(), camera.ID)
	if err != nil || len(caps) != 3 {
		t.Fatalf("capability normalization: %+v %v", caps, err)
	}
	if !adapter.Owns(string(camera.ID)) || len(adapter.CameraIDs()) != 1 {
		t.Fatal("adapter did not retain configured camera routing identity")
	}
	status, err := adapter.Status(context.Background(), string(camera.ID))
	if err != nil {
		t.Fatal(err)
	}
	var statusPayload map[string]any
	if json.Unmarshal(status, &statusPayload) != nil {
		t.Fatal("invalid runtime JSON")
	}
	response, err := adapter.Command(context.Background(), string(camera.ID), "start_stream", "req-1")
	if err != nil || len(response) == 0 {
		t.Fatalf("command: %s %v", response, err)
	}
}

func TestAdapterRejectsMalformedAndUnknownCameraData(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/cameras" {
			_, _ = w.Write([]byte(`{"records":[{"source_camera_id":"","label":"x"}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	adapter, err := New(server.URL, "token", domain.SourceSystem{ID: "source", Type: domain.SourceCamera}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.ListCameras(context.Background()); err == nil {
		t.Fatal("incomplete source record was accepted")
	}
	if _, err := adapter.ReadCamera(context.Background(), "TM-CAM-9999"); err == nil {
		t.Fatal("unknown camera was accepted")
	}
}

func TestAdapterRequestTimeoutIsBounded(t *testing.T) {
	requestEntered := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(requestEntered)
		time.Sleep(250 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":1,"type":"command_response","success":true}`))
	}))
	defer server.Close()

	adapter, err := New(server.URL, "lab-token", domain.SourceSystem{ID: "vcam_test", Type: domain.SourceCamera}, 75*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}

	started := time.Now()
	_, err = adapter.Command(context.Background(), "TM-CAM-0005", "start_stream", "timeout-test")
	if err == nil {
		t.Fatal("adapter request unexpectedly succeeded without a response")
	}
	select {
	case <-requestEntered:
	case <-time.After(time.Second):
		t.Fatal("lab request was not received")
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("adapter timeout was not bounded: %s", elapsed)
	}
}
