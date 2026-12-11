package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("APP_ENV", "")
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("DATABASE_URL", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddress != ":8080" || cfg.LogLevel != "info" || cfg.DatabaseURL != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadForCameraIgnoresISPConfiguration(t *testing.T) {
	t.Setenv("GENIEACS_TIMEOUT", "not-a-duration")
	t.Setenv("VIRTUAL_OLT_TIMEOUT", "not-a-duration")
	t.Setenv("VIRTUAL_BNG_FRESHNESS", "not-a-duration")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("ONVIF_CAMERAS_JSON", "")
	t.Setenv("CAMERA_CONTROL_SERVICE_URL", "")
	t.Setenv("CAMERA_CONTROL_TOKEN", "")
	t.Setenv("VIRTUAL_CAMERA_LAB_TOKEN", "")
	t.Setenv("CAMERA_CONTROL_TOKEN", "")
	t.Setenv("VIRTUAL_CAMERA_LAB_URL", "")
	t.Setenv("VIRTUAL_CAMERA_LAB_IDS", "")
	if _, err := LoadFor(ModeCamera); err != nil {
		t.Fatalf("camera-only config should not validate ISP source settings: %v", err)
	}
}

func TestLoopbackHTTPAuthRequiresLoopbackListener(t *testing.T) {
	for _, address := range []string{"127.0.0.1:8080", "localhost:8080", "[::1]:8080"} {
		t.Run(address, func(t *testing.T) {
			setLoopbackHTTPAuthEnv(t, address)
			if _, err := LoadFor(ModeCamera); err != nil {
				t.Fatalf("loopback listener rejected: %v", err)
			}
		})
	}
	for _, address := range []string{":8080", "0.0.0.0:8080", "[::]:8080", "192.168.1.4:8080"} {
		t.Run(address, func(t *testing.T) {
			setLoopbackHTTPAuthEnv(t, address)
			t.Setenv("APP_ENV", "production")
			if _, err := LoadFor(ModeCamera); err == nil {
				t.Fatalf("non-loopback or wildcard listener accepted: %s", address)
			}
		})
	}
	t.Run("development container listener", func(t *testing.T) {
		setLoopbackHTTPAuthEnv(t, ":8080")
		if _, err := LoadFor(ModeCamera); err != nil {
			t.Fatalf("development container listener rejected: %v", err)
		}
	})
}

func setLoopbackHTTPAuthEnv(t *testing.T, address string) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	t.Setenv("HTTP_ADDR", address)
	t.Setenv("CAMERA_AUTH_PROFILE", "secure")
	t.Setenv("CAMERA_OIDC_ISSUER", "http://localhost:9000/application/o/camera/")
	t.Setenv("CAMERA_OIDC_CLIENT_ID", "synthetic-client")
	t.Setenv("CAMERA_OIDC_CLIENT_SECRET", "synthetic-secret")
	t.Setenv("CAMERA_OIDC_REDIRECT_URI", "http://localhost:8080/oidc/callback")
	t.Setenv("CAMERA_AUTH_PUBLIC_ORIGIN", "http://localhost:8080")
	t.Setenv("CAMERA_BFF_SESSION_ENCRYPTION_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	t.Setenv("CAMERA_AUTH_PRINCIPALS_JSON", `[{"issuer":"http://localhost:9000/application/o/camera/","subject":"synthetic-subject","principal_id":"synthetic-principal","tenant_id":"synthetic-tenant","camera_ids":["TM-CAM-0005"]}]`)
	t.Setenv("MEDIAMTX_AUTH_CALLBACK_SECRET", "test-only-callback-secret-value-00000001")
	t.Setenv("MEDIAMTX_API_USERNAME", "test-api")
	t.Setenv("MEDIAMTX_API_PASSWORD", "test-api-password")
	t.Setenv("MEDIAMTX_PUBLISHER_USERNAME", "test-publisher")
	t.Setenv("MEDIAMTX_PUBLISHER_PASSWORD", "test-publisher-password")
}

func TestSecureMediaGrantLifetimeDoesNotOutliveBFFIdleSession(t *testing.T) {
	setLoopbackHTTPAuthEnv(t, "localhost:8080")
	t.Setenv("MEDIA_SESSION_TTL", "31m")
	if _, err := LoadFor(ModeCamera); err == nil {
		t.Fatal("secure playback grant may not outlive the BFF idle session")
	}
}

func TestDevelopmentFixtureMediaCredentialsRejectedOutsideDevelopment(t *testing.T) {
	setLoopbackHTTPAuthEnv(t, "localhost:8080")
	t.Setenv("APP_ENV", "production")
	t.Setenv("HTTP_ADDR", ":8080")
	t.Setenv("CAMERA_OIDC_ISSUER", "https://idp.example.invalid/application/o/camera/")
	t.Setenv("CAMERA_OIDC_REDIRECT_URI", "https://camera.example.invalid/auth/callback")
	t.Setenv("CAMERA_AUTH_PUBLIC_ORIGIN", "https://camera.example.invalid")
	t.Setenv("CAMERA_AUTH_PRINCIPALS_JSON", `[{"issuer":"https://idp.example.invalid/application/o/camera/","subject":"synthetic-subject","principal_id":"synthetic-principal","tenant_id":"synthetic-tenant","camera_ids":["TM-CAM-0005"]}]`)
	t.Setenv("MEDIAMTX_AUTH_CALLBACK_SECRET", "camemu-development-callback-secret-change-me-0001")
	t.Setenv("MEDIAMTX_API_USERNAME", "camemu-api")
	t.Setenv("MEDIAMTX_API_PASSWORD", "camemu-development-api-password-0001")
	t.Setenv("MEDIAMTX_PUBLISHER_USERNAME", "camemu-publisher")
	t.Setenv("MEDIAMTX_PUBLISHER_PASSWORD", "camemu-development-publisher-password-0001")
	if _, err := LoadFor(ModeCamera); err == nil {
		t.Fatal("development fixture MediaMTX credentials were accepted in production mode")
	}
}

func TestCameraLabConfigIsOptionalButExplicitWhenEnabled(t *testing.T) {
	t.Setenv("CAMERA_CONTROL_SERVICE_URL", "")
	t.Setenv("VIRTUAL_CAMERA_LAB_URL", "")
	t.Setenv("CAMERA_CONTROL_TOKEN", "")
	if _, err := LoadFor(ModeCamera); err != nil {
		t.Fatalf("optional camera lab blocked camera startup: %v", err)
	}
	t.Setenv("VIRTUAL_CAMERA_LAB_URL", "http://virtual-camera-lab:8096")
	if _, err := LoadFor(ModeCamera); err == nil {
		t.Fatal("lab URL without control token/IDs must fail validation")
	}
	t.Setenv("VIRTUAL_CAMERA_LAB_TOKEN", "test-token")
	t.Setenv("VIRTUAL_CAMERA_LAB_IDS", "TM-CAM-0005,TM-CAM-0006,TM-CAM-0007")
	cfg, err := LoadFor(ModeCamera)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.VirtualCameraLabIDs) != 3 {
		t.Fatalf("expected three IDs: %+v", cfg.VirtualCameraLabIDs)
	}
	t.Setenv("VIRTUAL_CAMERA_LAB_IDS", "TM-CAM-0005,TM-CAM-0005")
	if _, err = LoadFor(ModeCamera); err == nil {
		t.Fatal("duplicate lab camera control ID accepted")
	}
}

func TestLoadCameraCatalogConfig(t *testing.T) {
	t.Setenv("VIRTUAL_CAMERA_CATALOG_JSON", `[
		{"camera_id":"TM-CAM-0005","model":"Indoor fixture","profile_id":"camprof_tm_virtual_main"},
		{"camera_id":"TM-CAM-0006","model":"Outdoor fixture","profile_id":"camprof_tm_virtual_main"},
		{"camera_id":"TM-CAM-0007","model":"Indoor fixture","profile_id":"camprof_tm_virtual_main"},
		{"camera_id":"TM-CAM-0008","model":"Outdoor fixture","profile_id":"camprof_tm_virtual_main"}
	]`)
	t.Setenv("CAMERA_CONTROL_SERVICE_URL", "http://camera-webrtc-server:8095")
	t.Setenv("CAMERA_CONTROL_TOKEN", "isolated-test-control-token")
	t.Setenv("VIRTUAL_CAMERA_LAB_URL", "")
	setLoopbackHTTPAuthEnv(t, ":8080")
	t.Setenv("CAMERA_AUTH_PRINCIPALS_JSON", `[{"issuer":"http://localhost:9000/application/o/camera/","subject":"synthetic-subject","principal_id":"synthetic-principal","tenant_id":"synthetic-tenant","camera_ids":["TM-CAM-0005","TM-CAM-0006","TM-CAM-0007","TM-CAM-0008"]}]`)
	cfg, err := LoadFor(ModeCamera)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.VirtualCameraCatalog) != 4 || cfg.VirtualCameraCatalog[0].CameraID != "TM-CAM-0005" || cfg.VirtualCameraCatalog[3].CameraID != "TM-CAM-0008" {
		t.Fatalf("unexpected camera catalog config: %#v", cfg.VirtualCameraCatalog)
	}
}

func TestParseVirtualCameraCatalogRejectsMalformedAndDuplicateEntries(t *testing.T) {
	cases := []struct {
		name string
		json string
	}{
		{name: "not array", json: `{"camera_id":"TM-CAM-0005"}`},
		{name: "empty array", json: `[]`},
		{name: "missing required field", json: `[{"camera_id":"TM-CAM-0005","model":"fixture"}]`},
		{name: "duplicate camera ID", json: `[{"camera_id":"TM-CAM-0005","model":"a","profile_id":"p1"},{"camera_id":"TM-CAM-0005","model":"b","profile_id":"p2"}]`},
		{name: "unknown field", json: `[{"camera_id":"TM-CAM-0005","model":"a","profile_id":"p1","token":"secret"}]`},
		{name: "trailing JSON", json: `[{"camera_id":"TM-CAM-0005","model":"a","profile_id":"p1"}] []`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseVirtualCameraCatalog(tc.json); err == nil {
				t.Fatal("invalid catalog accepted")
			}
		})
	}
}

func TestConfiguredCameraCatalogRequiresExistingControlClient(t *testing.T) {
	t.Setenv("VIRTUAL_CAMERA_CATALOG_JSON", `[{"camera_id":"TM-CAM-0005","model":"fixture","profile_id":"profile-main"}]`)
	t.Setenv("CAMERA_CONTROL_SERVICE_URL", "")
	t.Setenv("CAMERA_CONTROL_TOKEN", "")
	if _, err := LoadFor(ModeCamera); err == nil || !strings.Contains(err.Error(), "CAMERA_CONTROL_SERVICE_URL") {
		t.Fatalf("catalog without Pion control client should fail explicitly, got %v", err)
	}
}

func TestLoadForISPDoesNotRequireCameraConfiguration(t *testing.T) {
	t.Setenv("ONVIF_TIMEOUT", "not-a-duration")
	t.Setenv("ONVIF_CAMERAS_JSON", "not-json")
	t.Setenv("MEDIA_SESSION_TTL", "not-a-duration")
	t.Setenv("MEDIAMTX_WEBRTC_BASE_URL", "not-a-url")
	t.Setenv("CAMERA_CONTROL_SERVICE_URL", "http://camera-webrtc-server:8095")
	t.Setenv("CAMERA_CONTROL_TOKEN", "")
	if _, err := LoadFor(ModeISP); err != nil {
		t.Fatalf("ISP-only config should not validate camera settings: %v", err)
	}
}

func TestLoadForRejectsUnknownMode(t *testing.T) {
	if _, err := LoadFor(Mode("unknown")); err == nil {
		t.Fatal("unknown deployment mode must be rejected")
	}
}

func TestLoadCORSOrigins(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", " http://localhost:18080,https://ops.example.test,http://localhost:18080 ")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.CORSAllowedOrigins) != 2 || cfg.CORSAllowedOrigins[0] != "http://localhost:18080" || cfg.CORSAllowedOrigins[1] != "https://ops.example.test" {
		t.Fatalf("unexpected origins: %#v", cfg.CORSAllowedOrigins)
	}
	t.Setenv("CORS_ALLOWED_ORIGINS", "*")
	if _, err := Load(); err == nil {
		t.Fatal("wildcard origin should be rejected")
	}
}

func TestLoadRejectsInvalidLogLevel(t *testing.T) {
	t.Setenv("LOG_LEVEL", "trace")
	if _, err := Load(); err == nil {
		t.Fatal("invalid log level must be rejected")
	}
}

func TestLoadGenieACSConfigurationAndValidation(t *testing.T) {
	t.Setenv("GENIEACS_BASE_URL", "http://acs.example:7557")
	t.Setenv("GENIEACS_TIMEOUT", "7s")
	t.Setenv("GENIEACS_DEVICE_FRESHNESS", "9m")
	t.Setenv("GENIEACS_MAX_RESPONSE_BYTES", "4096")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GenieACSBaseURL != "http://acs.example:7557" || cfg.GenieACSTimeout != "7s" || cfg.GenieACSFreshness != "9m" || cfg.GenieACSMaxResponseBytes != 4096 {
		t.Fatalf("unexpected GenieACS config: %+v", cfg)
	}
	t.Setenv("GENIEACS_TIMEOUT", "0s")
	if _, err := Load(); err == nil {
		t.Fatal("zero timeout must be rejected")
	}
}

func TestLoadONVIFConfiguredCamerasResolveCredentialsFromEnvironment(t *testing.T) {
	t.Setenv("ONVIF_TIMEOUT", "8s")
	t.Setenv("CAMERA_USER", "operator")
	t.Setenv("CAMERA_PASSWORD", "secret-value")
	t.Setenv("ONVIF_CAMERAS_JSON", `[{"key":"front","label":"Front Door","canonical_id":"TM-CAM-0003","endpoint":"http://camera.local/onvif/device","source_system_id":"camera_lab","username_env":"CAMERA_USER","password_env":"CAMERA_PASSWORD"}]`)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ONVIFTimeout != "8s" || len(cfg.ONVIFCameras) != 1 || cfg.ONVIFCameras[0].CanonicalID != "TM-CAM-0003" {
		t.Fatalf("unexpected ONVIF config: %+v", cfg)
	}
	if cfg.ONVIFCameras[0].Username != "operator" || cfg.ONVIFCameras[0].Password != "secret-value" {
		t.Fatal("credential environment references were not resolved")
	}
	encoded, err := json.Marshal(cfg.ONVIFCameras[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "secret-value") || strings.Contains(string(encoded), "operator") {
		t.Fatalf("credentials leaked from config JSON: %s", encoded)
	}
}

func TestLoadRejectsInvalidONVIFConfiguration(t *testing.T) {
	t.Setenv("ONVIF_CAMERAS_JSON", "{}")
	if _, err := Load(); err == nil {
		t.Fatal("object instead of array must be rejected")
	}
	t.Setenv("ONVIF_CAMERAS_JSON", `[{"key":"front","endpoint":"http://camera.local/device","source_system_id":"camera_lab","username_env":"MISSING_USER","password_env":"MISSING_PASSWORD"}]`)
	if _, err := Load(); err == nil {
		t.Fatal("missing credential references must be rejected")
	}
	t.Setenv("ONVIF_TIMEOUT", "0s")
	t.Setenv("ONVIF_CAMERAS_JSON", "")
	if _, err := Load(); err == nil {
		t.Fatal("zero ONVIF timeout must be rejected")
	}
}

func TestLoadMediaSessionConfiguration(t *testing.T) {
	t.Setenv("MEDIA_SESSION_TTL", "10m")
	t.Setenv("MEDIAMTX_WEBRTC_BASE_URL", "http://localhost:8889")
	t.Setenv("MEDIA_SESSION_MAPPINGS_JSON", `[{"camera_id":"cam_lab","path":"cam001","allowed_demo_subscriber_ids":["TM-SUB-0001"]}]`)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MediaSessionTTL != "10m" || len(cfg.MediaSessionMappings) != 1 || cfg.MediaSessionMappings[0].Path != "cam001" {
		t.Fatalf("unexpected media config: %+v", cfg)
	}
	t.Setenv("MEDIA_SESSION_MAPPINGS_JSON", `[{"camera_id":"cam_lab","path":"../private","allowed_demo_subscriber_ids":["TM-SUB-0001"]}]`)
	if _, err := Load(); err == nil {
		t.Fatal("unsafe MediaMTX path must be rejected")
	}
	t.Setenv("MEDIA_SESSION_MAPPINGS_JSON", `[{"camera_id":"cam_alpha","path":"shared","allowed_demo_subscriber_ids":["TM-SUB-0001"]},{"camera_id":"cam_beta","path":"shared","allowed_demo_subscriber_ids":["TM-SUB-0002"]}]`)
	if _, err := Load(); err == nil {
		t.Fatal("MediaMTX path reuse across cameras must be rejected")
	}
	t.Setenv("MEDIA_SESSION_MAPPINGS_JSON", `[{"camera_id":"cam_lab","path":"cam001","allowed_demo_subscriber_ids":[]}]`)
	cfg, err = Load()
	if err != nil || len(cfg.MediaSessionMappings) != 1 || len(cfg.MediaSessionMappings[0].AllowedDemoSubscribers) != 0 {
		t.Fatalf("secure media mapping without demo assignment should be accepted: cfg=%+v err=%v", cfg, err)
	}
	t.Setenv("MEDIA_SESSION_MAPPINGS_JSON", "")
	t.Setenv("MEDIA_SESSION_TTL", "2h")
	if _, err := Load(); err == nil {
		t.Fatal("media session TTL above the configured bound must be rejected")
	}
}

func TestLoadVirtualOLTConfiguration(t *testing.T) {
	t.Setenv("VIRTUAL_OLT_BASE_URL", "http://virtual-olt.example:8090")
	t.Setenv("VIRTUAL_OLT_TIMEOUT", "3s")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.VirtualOLTBaseURL != "http://virtual-olt.example:8090" || cfg.VirtualOLTTimeout != "3s" || cfg.VirtualOLTSourceSystemID == "" {
		t.Fatalf("unexpected VirtualOLT config: %+v", cfg)
	}
	t.Setenv("VIRTUAL_OLT_BASE_URL", "http://user:password@localhost:8090")
	if _, err := Load(); err == nil {
		t.Fatal("credential-bearing source URL must be rejected")
	}
	t.Setenv("VIRTUAL_OLT_BASE_URL", "http://localhost:8090")
	t.Setenv("VIRTUAL_OLT_TIMEOUT", "0s")
	if _, err := Load(); err == nil {
		t.Fatal("zero VirtualOLT timeout must be rejected")
	}
}

func TestLoadVirtualBNGConfiguration(t *testing.T) {
	t.Setenv("VIRTUAL_BNG_BASE_URL", "http://virtual-bng.example:8091")
	t.Setenv("VIRTUAL_BNG_TIMEOUT", "3s")
	t.Setenv("VIRTUAL_BNG_FRESHNESS", "4m")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.VirtualBNGBaseURL != "http://virtual-bng.example:8091" || cfg.VirtualBNGTimeout != "3s" || cfg.VirtualBNGFreshness != "4m" || cfg.VirtualBNGSourceSystemID == "" {
		t.Fatalf("unexpected VirtualBNG config: %+v", cfg)
	}
	t.Setenv("VIRTUAL_BNG_BASE_URL", "http://user:password@localhost:8091")
	if _, err := Load(); err == nil {
		t.Fatal("credential-bearing source URL must be rejected")
	}
}
