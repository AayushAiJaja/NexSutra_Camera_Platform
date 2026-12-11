package virtualcameralab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"isp_management_abstraction/internal/adapters"
	"isp_management_abstraction/internal/domain"
)

const maxBody = 1 << 20

type Adapter struct {
	base   string
	token  string
	source domain.SourceSystem
	client *http.Client
	mu     sync.RWMutex
	known  map[domain.CameraID]struct{}
}

func New(base, token string, source domain.SourceSystem, timeout time.Duration) (*Adapter, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.TrimSpace(token) == "" || timeout <= 0 || source.ID == "" {
		return nil, errors.New("virtual camera lab endpoint, token, timeout, and source identity are required")
	}
	return &Adapter{base: strings.TrimRight(u.String(), "/"), token: token, source: source, client: &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, known: make(map[domain.CameraID]struct{})}, nil
}

func (a *Adapter) Descriptor() adapters.Descriptor {
	return adapters.Descriptor{Type: "virtual-camera-lab", Version: "1", Sources: []domain.SourceType{domain.SourceCamera}}
}

type sourceCamera struct {
	ID          string `json:"source_camera_id"`
	Label       string `json:"label"`
	Vendor      string `json:"vendor"`
	Product     string `json:"product"`
	Online      bool   `json:"connected"`
	ProfileID   string `json:"source_profile_ref"`
	ProfileName string `json:"profile_label"`
	Codec       string `json:"codec"`
	Width       int    `json:"pixel_width"`
	Height      int    `json:"pixel_height"`
	FPS         int    `json:"frames_per_second"`
	RTSPPath    string `json:"publisher_path"`
}
type cameraList struct {
	Records []sourceCamera `json:"records"`
}
type profileList struct {
	Profiles []struct {
		ID     string  `json:"profile_ref"`
		Name   string  `json:"profile_label"`
		Codec  string  `json:"codec"`
		Width  int     `json:"pixel_width"`
		Height int     `json:"pixel_height"`
		FPS    float64 `json:"frames_per_second"`
	} `json:"profiles"`
}
type capabilityList struct {
	CameraRef string `json:"camera_ref"`
	Features  []struct {
		Feature string `json:"feature"`
		Device  string `json:"device"`
		Read    string `json:"read"`
	} `json:"features"`
}
type runtime struct {
	CameraID    string    `json:"camera_id"`
	State       string    `json:"state"`
	Streaming   bool      `json:"streaming"`
	StreamState string    `json:"stream_state"`
	StreamError string    `json:"stream_error,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (a *Adapter) ListCameras(ctx context.Context) ([]domain.Camera, error) {
	var result cameraList
	if err := a.get(ctx, "/v1/cameras", &result); err != nil {
		return nil, err
	}
	items := make([]domain.Camera, 0, len(result.Records))
	known := make(map[domain.CameraID]struct{}, len(result.Records))
	for _, record := range result.Records {
		camera, err := a.normalize(record)
		if err != nil {
			return nil, err
		}
		items = append(items, camera)
		known[camera.ID] = struct{}{}
	}
	a.mu.Lock()
	a.known = known
	a.mu.Unlock()
	return items, nil
}
func (a *Adapter) ReadCamera(ctx context.Context, id domain.CameraID) (domain.Camera, error) {
	var record sourceCamera
	if err := a.get(ctx, "/v1/cameras/"+url.PathEscape(string(id)), &record); err != nil {
		return domain.Camera{}, err
	}
	camera, err := a.normalize(record)
	if err == nil {
		a.remember(id)
	}
	return camera, err
}
func (a *Adapter) ReadCameraProfiles(ctx context.Context, id domain.CameraID) ([]domain.CameraProfile, error) {
	var result profileList
	if err := a.get(ctx, "/v1/cameras/"+url.PathEscape(string(id))+"/profiles", &result); err != nil {
		return nil, err
	}
	items := make([]domain.CameraProfile, 0, len(result.Profiles))
	for _, p := range result.Profiles {
		if p.ID == "" {
			return nil, invalid("profile identity is missing")
		}
		width, height := uint32(p.Width), uint32(p.Height)
		fps := p.FPS
		items = append(items, domain.CameraProfile{ID: domain.CameraProfileID(p.ID), CameraID: id, Name: p.Name, VideoEncoding: p.Codec, Resolution: &domain.CameraResolution{Width: width, Height: height}, FrameRate: &fps})
	}
	return items, nil
}
func (a *Adapter) ReadCameraCapabilities(ctx context.Context, id domain.CameraID) ([]domain.CameraCapability, error) {
	var result capabilityList
	if err := a.get(ctx, "/v1/cameras/"+url.PathEscape(string(id))+"/capabilities", &result); err != nil {
		return nil, err
	}
	items := make([]domain.CameraCapability, 0, len(result.Features))
	for _, f := range result.Features {
		feature := domain.CameraFeature(f.Feature)
		switch feature {
		case domain.CameraFeatureDeviceManagement, domain.CameraFeatureMedia, domain.CameraFeaturePTZ, domain.CameraFeatureEvents, domain.CameraFeatureImaging:
		default:
			return nil, invalid("unsupported camera feature")
		}
		device, ok1 := capState(f.Device)
		read, ok2 := capState(f.Read)
		if !ok1 || !ok2 {
			return nil, invalid("invalid capability state")
		}
		items = append(items, domain.CameraCapability{CameraID: id, Feature: feature, DeviceSupport: device, ReadSupport: read, EvaluatedAt: time.Now().UTC()})
	}
	return items, nil
}

func (a *Adapter) Status(ctx context.Context, id string) (json.RawMessage, error) {
	var value runtime
	if err := a.get(ctx, "/v1/cameras/"+url.PathEscape(id)+"/status", &value); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(value)
	return raw, err
}
func (a *Adapter) Command(ctx context.Context, id, command, requestID string) (json.RawMessage, error) {
	if !validCommand(command) {
		return nil, adapters.NewError(adapters.ErrorUnsupported, "virtual camera command", errors.New("unsupported command"))
	}
	var value json.RawMessage
	err := a.call(ctx, http.MethodPost, "/v1/cameras/"+url.PathEscape(id)+"/commands", map[string]string{"command": command, "request_id": requestID}, &value)
	return value, err
}
func (a *Adapter) CameraIDs() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	ids := make([]string, 0, len(a.known))
	for id := range a.known {
		ids = append(ids, string(id))
	}
	return ids
}
func (a *Adapter) Owns(id string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	_, ok := a.known[domain.CameraID(id)]
	return ok
}
func (a *Adapter) remember(id domain.CameraID) { a.mu.Lock(); a.known[id] = struct{}{}; a.mu.Unlock() }

func (a *Adapter) normalize(r sourceCamera) (domain.Camera, error) {
	id := domain.CameraID(r.ID)
	if id.Validate() != nil || r.Label == "" || r.Vendor == "" || r.Product == "" || r.ProfileID == "" {
		return domain.Camera{}, invalid("camera record is incomplete")
	}
	now := time.Now().UTC()
	state := domain.CameraManagementAvailable
	availability := domain.DataAvailable
	if !r.Online {
		state = domain.CameraManagementUnavailable
		availability = domain.DataUnavailable
	}
	ref := domain.SourceReference{ID: domain.SourceReferenceID("sr_vcam_lab_" + string(id)), SourceSystemID: a.source.ID, SourceLocalID: r.ID, Namespace: "virtual-camera-lab", SourceRecordID: r.ID, SchemaReference: "VirtualCameraLab-v1", ObservedAt: &now, ReceivedAt: &now}
	camera := domain.Camera{ID: id, DisplayName: r.Label, Manufacturer: r.Vendor, Model: r.Product, Status: domain.CameraStatus{ManagementState: state, Availability: availability, LastObservedAt: &now}, Sources: []domain.SourceReference{ref}, CreatedAt: now, UpdatedAt: now}
	if err := camera.Validate(); err != nil {
		return domain.Camera{}, invalid(err.Error())
	}
	return camera, nil
}

func (a *Adapter) get(ctx context.Context, path string, target any) error {
	return a.call(ctx, http.MethodGet, path, nil, target)
}
func (a *Adapter) call(ctx context.Context, method, path string, input, target any) error {
	var body *strings.Reader
	if input == nil {
		body = strings.NewReader("")
	} else {
		raw, err := json.Marshal(input)
		if err != nil {
			return invalid("request encoding failed")
		}
		body = strings.NewReader(string(raw))
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, body)
	if err != nil {
		return invalid("request construction failed")
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return adapters.NewError(adapters.ErrorSourceUnavailable, "virtual camera lab request", errors.New("source unavailable"))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return adapters.NewError(adapters.ErrorNotFound, "virtual camera lab read", nil)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return adapters.NewError(adapters.ErrorAuthentication, "virtual camera lab request", nil)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return adapters.NewError(adapters.ErrorSourceUnavailable, "virtual camera lab request", fmt.Errorf("source status %d", resp.StatusCode))
	}
	decoder := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, maxBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return invalid("source returned malformed data")
	}
	return nil
}
func capState(v string) (domain.CapabilityState, bool) {
	s := domain.CapabilityState(v)
	switch s {
	case domain.CapabilitySupported, domain.CapabilityUnsupported, domain.CapabilityTemporarilyUnavailable, domain.CapabilityUnknown, domain.CapabilitySupportedWithLimitations:
		return s, true
	}
	return "", false
}
func invalid(message string) error {
	return adapters.NewError(adapters.ErrorInvalidResponse, "normalize virtual camera lab data", errors.New(message))
}
func validCommand(v string) bool {
	switch v {
	case "get_status", "get_capabilities", "start_stream", "stop_stream", "ping":
		return true
	}
	return false
}

var _ adapters.CameraReader = (*Adapter)(nil)
