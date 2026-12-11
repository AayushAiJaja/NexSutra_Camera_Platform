package config

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"isp_management_abstraction/internal/camera/identity"
)

type Config struct {
	Environment                string
	HTTPAddress                string
	LogLevel                   string
	DatabaseURL                string
	GenieACSBaseURL            string
	GenieACSSourceSystemID     string
	GenieACSSourceName         string
	GenieACSTimeout            string
	GenieACSFreshness          string
	GenieACSMaxResponseBytes   int64
	CORSAllowedOrigins         []string
	TelemetryInterval          string
	TelemetryRetention         string
	MigrationsDir              string
	ONVIFTimeout               string
	ONVIFCameras               []ONVIFCamera
	MediaSessionTTL            string
	MediaWebRTCBaseURL         string
	MediaMTXAPIBaseURL         string
	MediaMTXAuthCallbackSecret string
	MediaMTXAPIUsername        string
	MediaMTXAPIPassword        string
	MediaMTXPublisherUsername  string
	MediaMTXPublisherPassword  string
	MediaSessionMappings       []MediaSessionMapping
	VirtualOLTBaseURL          string
	VirtualOLTSourceSystemID   string
	VirtualOLTSourceName       string
	VirtualOLTTimeout          string
	VirtualBNGBaseURL          string
	VirtualBNGSourceSystemID   string
	VirtualBNGSourceName       string
	VirtualBNGTimeout          string
	VirtualBNGFreshness        string
	VirtualAAABaseURL          string
	VirtualAAASourceSystemID   string
	VirtualAAASourceName       string
	VirtualAAATimeout          string
	VirtualAAAFreshness        string
	VirtualDHCPBaseURL         string
	VirtualDHCPSourceSystemID  string
	VirtualDHCPSourceName      string
	VirtualDHCPTimeout         string
	VirtualDHCPFreshness       string
	CameraControlServiceURL    string
	CameraControlToken         string
	VirtualCameraID            string
	VirtualCameraModel         string
	VirtualCameraProfileID     string
	VirtualCameraCatalog       []VirtualCameraCatalogEntry
	VirtualCameraLabURL        string
	VirtualCameraLabToken      string
	VirtualCameraLabSourceID   string
	VirtualCameraLabSourceName string
	VirtualCameraLabTimeout    string
	VirtualCameraLabIDs        []string
	CameraAuth                 identity.Config
}

// Mode controls which product-specific configuration is validated at startup.
// Combined preserves the legacy server's validation behavior.
type Mode string

const (
	ModeCombined Mode = "combined"
	ModeCamera   Mode = "camera-only"
	ModeISP      Mode = "isp-only"
)

// MediaSessionMapping is explicit lab configuration, separate from camera
// identity and ONVIF metadata. It contains no source credentials or RTSP URI.
type MediaSessionMapping struct {
	ProfileID              string   `json:"camera_profile_id,omitempty"`
	CameraID               string   `json:"camera_id"`
	Path                   string   `json:"path"`
	SourceLabel            string   `json:"source_label,omitempty"`
	AllowedDemoSubscribers []string `json:"allowed_demo_subscriber_ids"`
	AudioEnabled           bool     `json:"audio_enabled,omitempty"`
}

// VirtualCameraCatalogEntry configures one static synthetic camera record.
// Device credentials and media paths are owned by their existing interfaces.
type VirtualCameraCatalogEntry struct {
	CameraID  string `json:"camera_id"`
	Model     string `json:"model"`
	ProfileID string `json:"profile_id"`
}

// ONVIFCamera contains credentials resolved from named environment variables;
// the JSON configuration itself contains only the secret references.
type ONVIFCamera struct {
	Key              string `json:"key"`
	Label            string `json:"label"`
	CanonicalID      string `json:"canonical_id,omitempty"`
	Endpoint         string `json:"endpoint"`
	SourceSystemID   string `json:"source_system_id"`
	SourceSystemName string `json:"source_system_name"`
	Username         string `json:"-"`
	Password         string `json:"-"`
	UsernameEnv      string `json:"username_env"`
	PasswordEnv      string `json:"password_env"`
}

func Load() (Config, error) {
	return LoadFor(ModeCombined)
}

// LoadFor reads the shared environment and validates only the selected
// deployment's configuration. An absent external source remains optional.
func LoadFor(mode Mode) (Config, error) {
	if mode != ModeCombined && mode != ModeCamera && mode != ModeISP {
		return Config{}, errors.New("deployment mode must be combined, camera-only, or isp-only")
	}
	var err error
	cfg := Config{
		Environment:                valueOr("APP_ENV", "development"),
		HTTPAddress:                valueOr("HTTP_ADDR", ":8080"),
		LogLevel:                   strings.ToLower(valueOr("LOG_LEVEL", "info")),
		DatabaseURL:                strings.TrimSpace(os.Getenv("DATABASE_URL")),
		GenieACSBaseURL:            valueOr("GENIEACS_BASE_URL", "http://localhost:7557"),
		GenieACSSourceSystemID:     valueOr("GENIEACS_SOURCE_SYSTEM_ID", "genieacs_local"),
		GenieACSSourceName:         valueOr("GENIEACS_SOURCE_NAME", "Local GenieACS"),
		GenieACSTimeout:            valueOr("GENIEACS_TIMEOUT", "5s"),
		GenieACSFreshness:          valueOr("GENIEACS_DEVICE_FRESHNESS", "5m"),
		GenieACSMaxResponseBytes:   int64ValueOr("GENIEACS_MAX_RESPONSE_BYTES", 16<<20),
		TelemetryInterval:          valueOr("TELEMETRY_COLLECTION_INTERVAL", "60s"),
		TelemetryRetention:         valueOr("TELEMETRY_RETENTION", "720h"),
		MigrationsDir:              valueOr("MIGRATIONS_DIR", "migrations"),
		ONVIFTimeout:               valueOr("ONVIF_TIMEOUT", "5s"),
		MediaSessionTTL:            valueOr("MEDIA_SESSION_TTL", "15m"),
		MediaWebRTCBaseURL:         valueOr("MEDIAMTX_WEBRTC_BASE_URL", "http://localhost:8889"),
		MediaMTXAPIBaseURL:         valueOr("MEDIAMTX_API_BASE_URL", "http://mediamtx:9997"),
		MediaMTXAuthCallbackSecret: strings.TrimSpace(os.Getenv("MEDIAMTX_AUTH_CALLBACK_SECRET")),
		MediaMTXAPIUsername:        strings.TrimSpace(os.Getenv("MEDIAMTX_API_USERNAME")),
		MediaMTXAPIPassword:        os.Getenv("MEDIAMTX_API_PASSWORD"),
		MediaMTXPublisherUsername:  strings.TrimSpace(os.Getenv("MEDIAMTX_PUBLISHER_USERNAME")),
		MediaMTXPublisherPassword:  os.Getenv("MEDIAMTX_PUBLISHER_PASSWORD"),
		CameraControlServiceURL:    strings.TrimSpace(os.Getenv("CAMERA_CONTROL_SERVICE_URL")),
		CameraControlToken:         strings.TrimSpace(os.Getenv("CAMERA_CONTROL_TOKEN")),
		VirtualCameraID:            valueOr("VIRTUAL_CAMERA_ID", "TM-CAM-0004"),
		VirtualCameraModel:         valueOr("CAMERA_MODEL", "TechMind Virtual Wi-Fi Camera"),
		VirtualCameraProfileID:     valueOr("VIRTUAL_CAMERA_PROFILE_ID", "camprof_tm_virtual_main"),
		VirtualCameraLabURL:        strings.TrimSpace(os.Getenv("VIRTUAL_CAMERA_LAB_URL")),
		VirtualCameraLabToken:      strings.TrimSpace(os.Getenv("VIRTUAL_CAMERA_LAB_TOKEN")),
		VirtualCameraLabSourceID:   valueOr("VIRTUAL_CAMERA_LAB_SOURCE_ID", "virtual_wifi_camera_lab"),
		VirtualCameraLabSourceName: valueOr("VIRTUAL_CAMERA_LAB_SOURCE_NAME", "Virtual Wi-Fi Camera Lab"),
		VirtualCameraLabTimeout:    valueOr("VIRTUAL_CAMERA_LAB_TIMEOUT", "3s"),
		VirtualOLTBaseURL:          strings.TrimSpace(os.Getenv("VIRTUAL_OLT_BASE_URL")),
		VirtualOLTSourceSystemID:   valueOr("VIRTUAL_OLT_SOURCE_SYSTEM_ID", "virtual_olt_lab"),
		VirtualOLTSourceName:       valueOr("VIRTUAL_OLT_SOURCE_NAME", "VirtualOLT Lab Source"),
		VirtualOLTTimeout:          valueOr("VIRTUAL_OLT_TIMEOUT", "5s"),
		VirtualBNGBaseURL:          strings.TrimSpace(os.Getenv("VIRTUAL_BNG_BASE_URL")),
		VirtualBNGSourceSystemID:   valueOr("VIRTUAL_BNG_SOURCE_SYSTEM_ID", "virtual_bng_lab"),
		VirtualBNGSourceName:       valueOr("VIRTUAL_BNG_SOURCE_NAME", "VirtualBNG Lab Source"),
		VirtualBNGTimeout:          valueOr("VIRTUAL_BNG_TIMEOUT", "5s"),
		VirtualBNGFreshness:        valueOr("VIRTUAL_BNG_FRESHNESS", "2m"),
		VirtualAAABaseURL:          strings.TrimSpace(os.Getenv("VIRTUAL_AAA_BASE_URL")),
		VirtualAAASourceSystemID:   valueOr("VIRTUAL_AAA_SOURCE_SYSTEM_ID", "virtual_aaa_lab"),
		VirtualAAASourceName:       valueOr("VIRTUAL_AAA_SOURCE_NAME", "VirtualAAA Lab Source"),
		VirtualAAATimeout:          valueOr("VIRTUAL_AAA_TIMEOUT", "5s"),
		VirtualAAAFreshness:        valueOr("VIRTUAL_AAA_FRESHNESS", "5m"),
		VirtualDHCPBaseURL:         strings.TrimSpace(os.Getenv("VIRTUAL_DHCP_BASE_URL")),
		VirtualDHCPSourceSystemID:  valueOr("VIRTUAL_DHCP_SOURCE_SYSTEM_ID", "virtual_dhcp_lab"),
		VirtualDHCPSourceName:      valueOr("VIRTUAL_DHCP_SOURCE_NAME", "VirtualDHCP Lab Source"),
		VirtualDHCPTimeout:         valueOr("VIRTUAL_DHCP_TIMEOUT", "5s"),
		VirtualDHCPFreshness:       valueOr("VIRTUAL_DHCP_FRESHNESS", "5m"),
	}
	if mode == ModeCamera {
		cfg.CameraAuth, err = identity.LoadConfig(os.Getenv)
		if err != nil {
			return Config{}, err
		}
	} else {
		cfg.CameraAuth = identity.Config{Profile: "development"}
	}
	cfg.CORSAllowedOrigins, err = parseOrigins(os.Getenv("CORS_ALLOWED_ORIGINS"))
	if err != nil {
		return Config{}, err
	}
	if cfg.HTTPAddress == "" {
		return Config{}, errors.New("HTTP_ADDR must not be empty")
	}
	if mode == ModeCamera && cfg.CameraAuth.RequiresLoopbackListener() && !isLoopbackListenAddress(cfg.HTTPAddress) && !strings.EqualFold(strings.TrimSpace(cfg.Environment), "development") {
		return Config{}, errors.New("HTTP_ADDR must bind to a loopback address when camera auth uses loopback HTTP")
	}
	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return Config{}, errors.New("LOG_LEVEL must be debug, info, warn, or error")
	}
	if strings.TrimSpace(cfg.Environment) == "" {
		return Config{}, errors.New("APP_ENV must not be empty")
	}
	if mode != ModeCamera && (strings.TrimSpace(cfg.GenieACSBaseURL) == "" || strings.TrimSpace(cfg.GenieACSSourceSystemID) == "" || strings.TrimSpace(cfg.GenieACSSourceName) == "") {
		return Config{}, errors.New("GenieACS URL, source system ID, and source name must not be empty")
	}
	if mode != ModeCamera && (timeErr(cfg.GenieACSTimeout) != nil || mustDuration(cfg.GenieACSTimeout) <= 0) {
		return Config{}, errors.New("GENIEACS_TIMEOUT must be a positive duration")
	}
	if mode != ModeCamera && (timeErr(cfg.GenieACSFreshness) != nil || mustDuration(cfg.GenieACSFreshness) <= 0) {
		return Config{}, errors.New("GENIEACS_DEVICE_FRESHNESS must be a positive duration")
	}
	if mode != ModeCamera && cfg.GenieACSMaxResponseBytes <= 0 {
		return Config{}, errors.New("GENIEACS_MAX_RESPONSE_BYTES must be positive")
	}
	if mode != ModeCamera {
		for name, value := range map[string]string{"TELEMETRY_COLLECTION_INTERVAL": cfg.TelemetryInterval, "TELEMETRY_RETENTION": cfg.TelemetryRetention} {
			d, e := time.ParseDuration(value)
			if e != nil || d <= 0 {
				return Config{}, errors.New(name + " must be a positive duration")
			}
		}
		if strings.TrimSpace(cfg.MigrationsDir) == "" {
			return Config{}, errors.New("MIGRATIONS_DIR must not be empty")
		}
	}
	if mode != ModeISP && (timeErr(cfg.ONVIFTimeout) != nil || mustDuration(cfg.ONVIFTimeout) <= 0) {
		return Config{}, errors.New("ONVIF_TIMEOUT must be a positive duration")
	}
	if mode != ModeCamera {
		if cfg.VirtualOLTBaseURL != "" {
			parsed, parseErr := url.Parse(cfg.VirtualOLTBaseURL)
			if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
				return Config{}, errors.New("VIRTUAL_OLT_BASE_URL must be an absolute HTTP(S) URL without credentials, query, or fragment")
			}
			if strings.TrimSpace(cfg.VirtualOLTSourceSystemID) == "" || strings.TrimSpace(cfg.VirtualOLTSourceName) == "" {
				return Config{}, errors.New("VirtualOLT SourceSystem ID and name must not be empty")
			}
		}
		if _, err := time.ParseDuration(cfg.VirtualOLTTimeout); err != nil || mustDuration(cfg.VirtualOLTTimeout) <= 0 {
			return Config{}, errors.New("VIRTUAL_OLT_TIMEOUT must be a positive duration")
		}
		if cfg.VirtualBNGBaseURL != "" {
			parsed, parseErr := url.Parse(cfg.VirtualBNGBaseURL)
			if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
				return Config{}, errors.New("VIRTUAL_BNG_BASE_URL must be an absolute HTTP(S) URL without credentials, query, or fragment")
			}
			if strings.TrimSpace(cfg.VirtualBNGSourceSystemID) == "" || strings.TrimSpace(cfg.VirtualBNGSourceName) == "" {
				return Config{}, errors.New("VirtualBNG SourceSystem ID and name must not be empty")
			}
		}
		if _, err := time.ParseDuration(cfg.VirtualBNGTimeout); err != nil || mustDuration(cfg.VirtualBNGTimeout) <= 0 {
			return Config{}, errors.New("VIRTUAL_BNG_TIMEOUT must be a positive duration")
		}
		if _, err := time.ParseDuration(cfg.VirtualBNGFreshness); err != nil || mustDuration(cfg.VirtualBNGFreshness) <= 0 {
			return Config{}, errors.New("VIRTUAL_BNG_FRESHNESS must be a positive duration")
		}
		for _, v := range []struct{ name, base, id, sourceName, timeout, freshness string }{{"VIRTUAL_AAA", cfg.VirtualAAABaseURL, cfg.VirtualAAASourceSystemID, cfg.VirtualAAASourceName, cfg.VirtualAAATimeout, cfg.VirtualAAAFreshness}, {"VIRTUAL_DHCP", cfg.VirtualDHCPBaseURL, cfg.VirtualDHCPSourceSystemID, cfg.VirtualDHCPSourceName, cfg.VirtualDHCPTimeout, cfg.VirtualDHCPFreshness}} {
			if v.base != "" {
				u, e := url.Parse(v.base)
				if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
					return Config{}, errors.New(v.name + "_BASE_URL must be an absolute HTTP(S) URL without credentials, query, or fragment")
				}
				if strings.TrimSpace(v.id) == "" || strings.TrimSpace(v.sourceName) == "" {
					return Config{}, errors.New(v.name + " source ID and name must not be empty")
				}
			}
			for _, item := range []struct{ name, value string }{{v.name + "_TIMEOUT", v.timeout}, {v.name + "_FRESHNESS", v.freshness}} {
				d, e := time.ParseDuration(item.value)
				if e != nil || d <= 0 {
					return Config{}, errors.New(item.name + " must be a positive duration")
				}
			}
		}
	}
	if mode != ModeISP {
		cfg.ONVIFCameras, err = parseONVIFCameras(os.Getenv("ONVIF_CAMERAS_JSON"))
		if err != nil {
			return Config{}, err
		}
		cfg.VirtualCameraCatalog, err = parseVirtualCameraCatalog(os.Getenv("VIRTUAL_CAMERA_CATALOG_JSON"))
		if err != nil {
			return Config{}, err
		}
	}
	if mode != ModeISP && (timeErr(cfg.MediaSessionTTL) != nil || mustDuration(cfg.MediaSessionTTL) <= 0 || mustDuration(cfg.MediaSessionTTL) > time.Hour) {
		return Config{}, errors.New("MEDIA_SESSION_TTL must be a positive duration no greater than one hour")
	}
	if mode == ModeCamera && cfg.CameraAuth.Profile == identity.ProfileSecure && mustDuration(cfg.MediaSessionTTL) > 30*time.Minute {
		return Config{}, errors.New("secure MEDIA_SESSION_TTL must not exceed the BFF idle session lifetime of 30 minutes")
	}
	if mode != ModeISP {
		cfg.MediaSessionMappings, err = parseMediaSessionMappings(os.Getenv("MEDIA_SESSION_MAPPINGS_JSON"))
		if err != nil {
			return Config{}, err
		}
	}
	parsedMediaURL, parseErr := url.Parse(cfg.MediaWebRTCBaseURL)
	if mode != ModeISP && (parseErr != nil || (parsedMediaURL.Scheme != "http" && parsedMediaURL.Scheme != "https") || parsedMediaURL.Host == "" || parsedMediaURL.User != nil || parsedMediaURL.RawQuery != "" || parsedMediaURL.Fragment != "" || parsedMediaURL.Scheme == "http" && !isLoopbackHost(parsedMediaURL.Hostname())) {
		return Config{}, errors.New("MEDIAMTX_WEBRTC_BASE_URL must be an absolute HTTP(S) base URL without credentials, query, or fragment")
	}
	parsedMediaAPIURL, mediaAPIParseErr := url.Parse(cfg.MediaMTXAPIBaseURL)
	if mode != ModeISP && (mediaAPIParseErr != nil || (parsedMediaAPIURL.Scheme != "http" && parsedMediaAPIURL.Scheme != "https") || parsedMediaAPIURL.Host == "" || parsedMediaAPIURL.User != nil || parsedMediaAPIURL.RawQuery != "" || parsedMediaAPIURL.Fragment != "") {
		return Config{}, errors.New("MEDIAMTX_API_BASE_URL must be an absolute HTTP(S) URL without credentials, query, or fragment")
	}
	mediaAuthValues := []string{cfg.MediaMTXAuthCallbackSecret, cfg.MediaMTXAPIUsername, cfg.MediaMTXAPIPassword, cfg.MediaMTXPublisherUsername, cfg.MediaMTXPublisherPassword}
	configuredMediaAuth := 0
	for _, value := range mediaAuthValues {
		if value != "" {
			configuredMediaAuth++
		}
	}
	if mode == ModeCamera && cfg.CameraAuth.Profile == identity.ProfileSecure && (configuredMediaAuth != len(mediaAuthValues) || len(cfg.MediaMTXAuthCallbackSecret) < 32 || cfg.MediaMTXAPIUsername == cfg.MediaMTXPublisherUsername) {
		return Config{}, errors.New("secure camera mode requires distinct MediaMTX callback, API, and publisher credentials")
	}
	if configuredMediaAuth != 0 && configuredMediaAuth != len(mediaAuthValues) {
		return Config{}, errors.New("MediaMTX callback, API, and publisher credentials must be configured together")
	}
	if !strings.EqualFold(strings.TrimSpace(cfg.Environment), "development") {
		for _, value := range mediaAuthValues {
			if strings.Contains(value, "-development-") || strings.HasPrefix(value, "sim01-") || strings.HasPrefix(value, "camemu-") {
				return Config{}, errors.New("development fixture MediaMTX credentials cannot be used outside development mode")
			}
		}
	}
	if mode != ModeISP && (cfg.CameraControlServiceURL == "") != (cfg.CameraControlToken == "") {
		return Config{}, errors.New("CAMERA_CONTROL_SERVICE_URL and CAMERA_CONTROL_TOKEN must be configured together")
	}
	if mode != ModeISP && cfg.CameraControlServiceURL != "" {
		u, e := url.Parse(cfg.CameraControlServiceURL)
		if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return Config{}, errors.New("CAMERA_CONTROL_SERVICE_URL must be an absolute HTTP(S) URL without credentials, query, or fragment")
		}
	}
	if mode == ModeCamera && len(cfg.VirtualCameraCatalog) > 0 && cfg.CameraControlServiceURL == "" {
		return Config{}, errors.New("CAMERA_CONTROL_SERVICE_URL and CAMERA_CONTROL_TOKEN are required when VIRTUAL_CAMERA_CATALOG_JSON is configured")
	}
	if mode != ModeISP && cfg.VirtualCameraLabURL != "" {
		u, e := url.Parse(cfg.VirtualCameraLabURL)
		if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return Config{}, errors.New("VIRTUAL_CAMERA_LAB_URL must be an absolute HTTP(S) URL without credentials, query, or fragment")
		}
		if cfg.VirtualCameraLabToken == "" || strings.TrimSpace(cfg.VirtualCameraLabSourceID) == "" || strings.TrimSpace(cfg.VirtualCameraLabSourceName) == "" {
			return Config{}, errors.New("virtual camera lab token and source identity are required when the lab URL is configured")
		}
		if _, e := time.ParseDuration(cfg.VirtualCameraLabTimeout); e != nil || mustDuration(cfg.VirtualCameraLabTimeout) <= 0 {
			return Config{}, errors.New("VIRTUAL_CAMERA_LAB_TIMEOUT must be a positive duration")
		}
		seenLabIDs := make(map[string]bool)
		for _, raw := range strings.Split(os.Getenv("VIRTUAL_CAMERA_LAB_IDS"), ",") {
			id := strings.TrimSpace(raw)
			if id != "" {
				if seenLabIDs[id] {
					return Config{}, errors.New("VIRTUAL_CAMERA_LAB_IDS must be unique")
				}
				seenLabIDs[id] = true
				cfg.VirtualCameraLabIDs = append(cfg.VirtualCameraLabIDs, id)
			}
		}
		if len(cfg.VirtualCameraLabIDs) == 0 {
			return Config{}, errors.New("VIRTUAL_CAMERA_LAB_IDS must list configured lab camera IDs")
		}
	}
	return cfg, nil
}

func parseVirtualCameraCatalog(raw string) ([]VirtualCameraCatalogEntry, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var entries []VirtualCameraCatalogEntry
	if err := decoder.Decode(&entries); err != nil || entries == nil {
		return nil, errors.New("VIRTUAL_CAMERA_CATALOG_JSON must be a non-empty JSON array of camera_id, model, and profile_id entries")
	}
	var extra any
	if !errors.Is(decoder.Decode(&extra), io.EOF) || len(entries) == 0 {
		return nil, errors.New("VIRTUAL_CAMERA_CATALOG_JSON must be a non-empty JSON array")
	}
	seen := make(map[string]bool, len(entries))
	for i := range entries {
		entry := &entries[i]
		entry.CameraID = strings.TrimSpace(entry.CameraID)
		entry.Model = strings.TrimSpace(entry.Model)
		entry.ProfileID = strings.TrimSpace(entry.ProfileID)
		if entry.CameraID == "" || entry.Model == "" || entry.ProfileID == "" {
			return nil, errors.New("each VIRTUAL_CAMERA_CATALOG_JSON entry requires camera_id, model, and profile_id")
		}
		if seen[entry.CameraID] {
			return nil, errors.New("VIRTUAL_CAMERA_CATALOG_JSON camera IDs must be unique")
		}
		seen[entry.CameraID] = true
	}
	return entries, nil
}

func timeErr(value string) error { _, err := time.ParseDuration(value); return err }

func parseMediaSessionMappings(raw string) ([]MediaSessionMapping, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var mappings []MediaSessionMapping
	if err := json.Unmarshal([]byte(raw), &mappings); err != nil {
		return nil, errors.New("MEDIA_SESSION_MAPPINGS_JSON must be a valid JSON array")
	}
	seen := make(map[string]bool)
	pathOwners := make(map[string]string)
	for i := range mappings {
		mapping := &mappings[i]
		mapping.CameraID = strings.TrimSpace(mapping.CameraID)
		mapping.ProfileID = strings.TrimSpace(mapping.ProfileID)
		mapping.Path = strings.TrimSpace(mapping.Path)
		mapping.SourceLabel = strings.TrimSpace(mapping.SourceLabel)
		if mapping.CameraID == "" || !validMediaPathName(mapping.Path) {
			return nil, errors.New("each media mapping requires a camera_id and a single safe MediaMTX path name")
		}
		if owner, exists := pathOwners[mapping.Path]; exists && owner != mapping.CameraID {
			return nil, errors.New("MediaMTX paths must not be shared across different cameras")
		}
		pathOwners[mapping.Path] = mapping.CameraID
		key := mapping.CameraID + "\x00" + mapping.ProfileID
		if seen[key] {
			return nil, errors.New("media mapping camera/profile pairs must be unique")
		}
		seen[key] = true
		subscribers := make(map[string]bool)
		for j, id := range mapping.AllowedDemoSubscribers {
			id = strings.TrimSpace(id)
			if id == "" || subscribers[id] {
				return nil, errors.New("media mappings require non-empty unique demo subscriber IDs")
			}
			subscribers[id] = true
			mapping.AllowedDemoSubscribers[j] = id
		}
	}
	return mappings, nil
}

func validMediaPathName(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '_' && r != '-' && r != '.' {
			return false
		}
	}
	return true
}

func parseONVIFCameras(raw string) ([]ONVIFCamera, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var cameras []ONVIFCamera
	if err := json.Unmarshal([]byte(raw), &cameras); err != nil {
		return nil, errors.New("ONVIF_CAMERAS_JSON must be a valid JSON array")
	}
	seen := make(map[string]bool)
	for i := range cameras {
		camera := &cameras[i]
		camera.Key = strings.TrimSpace(camera.Key)
		camera.Label = strings.TrimSpace(camera.Label)
		camera.CanonicalID = strings.TrimSpace(camera.CanonicalID)
		camera.Endpoint = strings.TrimSpace(camera.Endpoint)
		camera.SourceSystemID = strings.TrimSpace(camera.SourceSystemID)
		camera.SourceSystemName = strings.TrimSpace(camera.SourceSystemName)
		if camera.Key == "" || camera.Endpoint == "" || camera.SourceSystemID == "" {
			return nil, errors.New("each ONVIF camera requires key, endpoint, and source_system_id")
		}
		unique := camera.SourceSystemID + "\x00" + camera.Key
		if seen[unique] {
			return nil, errors.New("ONVIF camera keys must be unique within a SourceSystem")
		}
		seen[unique] = true
		if (camera.UsernameEnv == "") != (camera.PasswordEnv == "") {
			return nil, errors.New("ONVIF username_env and password_env must be configured together")
		}
		if camera.UsernameEnv != "" {
			username, okUser := os.LookupEnv(camera.UsernameEnv)
			password, okPassword := os.LookupEnv(camera.PasswordEnv)
			if !okUser || !okPassword {
				return nil, errors.New("ONVIF camera credential environment reference is unavailable")
			}
			camera.Username, camera.Password = username, password
		}
		if camera.SourceSystemName == "" {
			camera.SourceSystemName = camera.Label
			if camera.SourceSystemName == "" {
				camera.SourceSystemName = camera.Key
			}
		}
	}
	return cameras, nil
}

func parseOrigins(raw string) ([]string, error) {
	seen := make(map[string]struct{})
	var origins []string
	for _, item := range strings.Split(raw, ",") {
		origin := strings.TrimSpace(item)
		if origin == "" {
			continue
		}
		parsed, err := url.Parse(origin)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil || origin == "*" {
			return nil, errors.New("CORS_ALLOWED_ORIGINS must contain exact HTTP(S) origins without paths or wildcards")
		}
		origin = parsed.Scheme + "://" + parsed.Host
		if _, ok := seen[origin]; ok {
			continue
		}
		seen[origin] = struct{}{}
		origins = append(origins, origin)
	}
	return origins, nil
}

func isLoopbackListenAddress(address string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(address))
	return err == nil && isLoopbackHost(strings.Trim(host, "[]"))
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func mustDuration(value string) time.Duration {
	duration, _ := time.ParseDuration(value)
	return duration
}

func int64ValueOr(key string, fallback int64) int64 {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return -1
	}
	return parsed
}

func valueOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
