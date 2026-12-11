package virtualcamera

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	cameraapi "isp_management_abstraction/internal/camera/api"
	cameracatalog "isp_management_abstraction/internal/camera/catalog"
	"isp_management_abstraction/internal/camera/identity"
	"isp_management_abstraction/internal/domain"
)

func TestCatalogEntriesExposeIndependentCameraProfiles(t *testing.T) {
	catalog, err := NewCatalogEntries([]Entry{
		{CameraID: "TM-CAM-0005", Model: "Synthetic Indoor", ProfileID: "camprof_tm_virtual_main"},
		{CameraID: "TM-CAM-0006", Model: "Synthetic Outdoor", ProfileID: "camprof_tm_virtual_main"},
		{CameraID: "TM-CAM-0007", Model: "Synthetic Indoor", ProfileID: "camprof_tm_virtual_main"},
		{CameraID: "TM-CAM-0008", Model: "Synthetic Outdoor", ProfileID: "camprof_tm_virtual_main"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cameras, err := catalog.ListCameras(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(cameras) != 4 {
		t.Fatalf("got %d cameras, want 4", len(cameras))
	}
	for _, entry := range []Entry{
		{CameraID: "TM-CAM-0005", Model: "Synthetic Indoor", ProfileID: "camprof_tm_virtual_main"},
		{CameraID: "TM-CAM-0006", Model: "Synthetic Outdoor", ProfileID: "camprof_tm_virtual_main"},
		{CameraID: "TM-CAM-0007", Model: "Synthetic Indoor", ProfileID: "camprof_tm_virtual_main"},
		{CameraID: "TM-CAM-0008", Model: "Synthetic Outdoor", ProfileID: "camprof_tm_virtual_main"},
	} {
		camera, err := catalog.ReadCamera(context.Background(), domain.CameraID(entry.CameraID))
		if err != nil || camera.Model != entry.Model {
			t.Fatalf("camera %s = model %q, err %v", entry.CameraID, camera.Model, err)
		}
		profiles, err := catalog.ReadCameraProfiles(context.Background(), domain.CameraID(entry.CameraID))
		if err != nil || len(profiles) != 1 || profiles[0].ID != domain.CameraProfileID(entry.ProfileID) || profiles[0].CameraID != domain.CameraID(entry.CameraID) {
			t.Fatalf("camera %s profiles = %#v, err %v", entry.CameraID, profiles, err)
		}
	}
	if _, err := catalog.ReadCamera(context.Background(), "TM-CAM-9999"); err == nil {
		t.Fatal("unconfigured camera was readable")
	}
}

func TestCatalogEntriesAreVisibleThroughCanonicalCameraAPI(t *testing.T) {
	catalog, err := NewCatalogEntries([]Entry{
		{CameraID: "TM-CAM-0005", Model: "Synthetic Indoor", ProfileID: "camprof_tm_virtual_main"},
		{CameraID: "TM-CAM-0006", Model: "Synthetic Outdoor", ProfileID: "camprof_tm_virtual_main"},
		{CameraID: "TM-CAM-0007", Model: "Synthetic Indoor", ProfileID: "camprof_tm_virtual_main"},
		{CameraID: "TM-CAM-0008", Model: "Synthetic Outdoor", ProfileID: "camprof_tm_virtual_main"},
	})
	if err != nil {
		t.Fatal(err)
	}
	service, err := cameracatalog.NewService(catalog)
	if err != nil {
		t.Fatal(err)
	}
	grants := make([]cameraapi.AccessGrant, 0, 4)
	for _, id := range []domain.CameraID{"TM-CAM-0005", "TM-CAM-0006", "TM-CAM-0007", "TM-CAM-0008"} {
		grants = append(grants, cameraapi.AccessGrant{PrincipalID: "fixture-subscriber", TenantID: "fixture-tenant", CameraID: id})
	}
	policy, err := cameraapi.NewConfiguredAccessPolicy(grants)
	if err != nil {
		t.Fatal(err)
	}
	api := cameraapi.NewHandlerWithAuthorization(service, nil, nil, policy)
	handler, err := identity.NewDevelopmentFixtureMiddleware(map[string]identity.Principal{
		"fixture-subscriber": {ID: "fixture-subscriber", Tenant: "fixture-tenant", Subject: "fixture-subscriber"},
	}, api)
	if err != nil {
		t.Fatal(err)
	}

	list := httptest.NewRecorder()
	listRequest := httptest.NewRequest(http.MethodGet, "/api/v1/cameras", nil)
	listRequest.Header.Set("X-Camera-Dev-Fixture", "fixture-subscriber")
	handler.ServeHTTP(list, listRequest)
	if list.Code != http.StatusOK {
		t.Fatalf("camera list status = %d, body %s", list.Code, list.Body.String())
	}
	var inventory struct {
		Items []struct {
			ID string `json:"camera_id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &inventory); err != nil {
		t.Fatal(err)
	}
	if len(inventory.Items) != 4 {
		t.Fatalf("canonical camera list returned %d items, want 4", len(inventory.Items))
	}

	profiles := httptest.NewRecorder()
	profileRequest := httptest.NewRequest(http.MethodGet, "/api/v1/cameras/TM-CAM-0008/profiles", nil)
	profileRequest.Header.Set("X-Camera-Dev-Fixture", "fixture-subscriber")
	handler.ServeHTTP(profiles, profileRequest)
	if profiles.Code != http.StatusOK {
		t.Fatalf("camera profile status = %d, body %s", profiles.Code, profiles.Body.String())
	}
	var profileResponse struct {
		Items []struct {
			ID       string `json:"camera_profile_id"`
			CameraID string `json:"camera_id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(profiles.Body.Bytes(), &profileResponse); err != nil {
		t.Fatal(err)
	}
	if len(profileResponse.Items) != 1 || profileResponse.Items[0].ID != "camprof_tm_virtual_main" || profileResponse.Items[0].CameraID != "TM-CAM-0008" {
		t.Fatalf("unexpected canonical camera profiles: %#v", profileResponse.Items)
	}
}

func TestNewCatalogEntriesRejectsMalformedAndDuplicateEntries(t *testing.T) {
	cases := []struct {
		name    string
		entries []Entry
	}{
		{name: "empty", entries: nil},
		{name: "missing ID", entries: []Entry{{Model: "Synthetic", ProfileID: "profile"}}},
		{name: "missing model", entries: []Entry{{CameraID: "TM-CAM-0005", ProfileID: "profile"}}},
		{name: "missing profile", entries: []Entry{{CameraID: "TM-CAM-0005", Model: "Synthetic"}}},
		{name: "duplicate ID", entries: []Entry{{CameraID: "TM-CAM-0005", Model: "A", ProfileID: "profile-a"}, {CameraID: "TM-CAM-0005", Model: "B", ProfileID: "profile-b"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewCatalogEntries(tc.entries); err == nil {
				t.Fatal("invalid catalog entries accepted")
			}
		})
	}
}
