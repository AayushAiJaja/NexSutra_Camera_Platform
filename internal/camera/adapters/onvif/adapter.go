package onvif

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"time"

	"isp_management_abstraction/internal/adapters"
	"isp_management_abstraction/internal/domain"
)

type DeviceConfig struct {
	Key         string
	Label       string
	CanonicalID string
	Endpoint    string
	Username    string
	Password    string
	Source      domain.SourceSystem
}

type configuredDevice struct {
	config DeviceConfig
	client *client
	id     domain.CameraID
}

type Adapter struct {
	devices map[domain.CameraID]configuredDevice
	ordered []configuredDevice
	timeout time.Duration
	now     func() time.Time
}

func NewAdapter(configs []DeviceConfig, timeout time.Duration) (*Adapter, error) {
	if timeout <= 0 {
		return nil, adapters.NewError(adapters.ErrorConfiguration, "configure ONVIF adapter", errors.New("positive timeout is required"))
	}
	a := &Adapter{devices: make(map[domain.CameraID]configuredDevice), timeout: timeout, now: func() time.Time { return time.Now().UTC() }}
	seenKeys := make(map[string]bool)
	for _, cfg := range configs {
		if strings.TrimSpace(cfg.Key) == "" || strings.TrimSpace(cfg.Endpoint) == "" {
			return nil, adapters.NewError(adapters.ErrorConfiguration, "configure ONVIF adapter", errors.New("camera key and endpoint are required"))
		}
		if err := cfg.Source.Validate(); err != nil {
			return nil, adapters.NewError(adapters.ErrorConfiguration, "configure ONVIF adapter", err)
		}
		if cfg.Source.Type != domain.SourceCamera {
			return nil, adapters.NewError(adapters.ErrorConfiguration, "configure ONVIF adapter", errors.New("camera SourceSystem type is required"))
		}
		parsed, err := url.Parse(cfg.Endpoint)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
			return nil, adapters.NewError(adapters.ErrorConfiguration, "configure ONVIF adapter", errors.New("camera endpoint must be an absolute HTTP(S) URL without embedded credentials"))
		}
		key := string(cfg.Source.ID) + "\x00" + cfg.Key
		if seenKeys[key] {
			return nil, adapters.NewError(adapters.ErrorConfiguration, "configure ONVIF adapter", errors.New("camera keys must be unique within a SourceSystem"))
		}
		seenKeys[key] = true
		cameraID := canonicalCameraID(cfg.Source, cfg.Key)
		if strings.TrimSpace(cfg.CanonicalID) != "" {
			cameraID = domain.CameraID(strings.TrimSpace(cfg.CanonicalID))
		}
		if err := cameraID.Validate(); err != nil {
			return nil, adapters.NewError(adapters.ErrorConfiguration, "configure ONVIF adapter", err)
		}
		if _, exists := a.devices[cameraID]; exists {
			return nil, adapters.NewError(adapters.ErrorConfiguration, "configure ONVIF adapter", errors.New("canonical camera IDs must be unique"))
		}
		c, err := newClient(cfg.Endpoint, cfg.Username, cfg.Password, timeout)
		if err != nil {
			return nil, err
		}
		device := configuredDevice{config: cfg, client: c, id: cameraID}
		a.devices[cameraID] = device
		a.ordered = append(a.ordered, device)
	}
	return a, nil
}

func (a *Adapter) Descriptor() adapters.Descriptor {
	return adapters.Descriptor{Type: "onvif", Version: "read-only-1", Sources: []domain.SourceType{domain.SourceCamera}}
}

func (a *Adapter) ListCameras(ctx context.Context) ([]domain.Camera, error) {
	result := make([]domain.Camera, 0, len(a.ordered))
	for _, device := range a.ordered {
		camera, err := a.readCamera(ctx, device)
		if err != nil {
			return nil, err
		}
		result = append(result, camera)
	}
	return result, nil
}

func (a *Adapter) ReadCamera(ctx context.Context, id domain.CameraID) (domain.Camera, error) {
	device, ok := a.devices[id]
	if !ok {
		return domain.Camera{}, domain.NewError(domain.ErrorNotFound, "read camera", "camera", nil)
	}
	return a.readCamera(ctx, device)
}

func (a *Adapter) readCamera(ctx context.Context, device configuredDevice) (domain.Camera, error) {
	info, err := device.client.getDeviceInformation(ctx)
	if err != nil {
		return domain.Camera{}, err
	}
	now := a.now().UTC()
	ref := sourceReference(device, "device-information", "GetDeviceInformation", now)
	camera := domain.Camera{ID: device.id, DisplayName: clean(device.config.Label), Manufacturer: clean(info.Manufacturer), Model: clean(info.Model), SerialNumber: clean(info.Serial), Firmware: clean(info.Firmware), HardwareID: clean(info.HardwareID), Status: domain.CameraStatus{ManagementState: domain.CameraManagementAvailable, Availability: domain.DataAvailable, LastObservedAt: &now}, Sources: []domain.SourceReference{ref}}
	camera.Identifiers = append(camera.Identifiers, domain.EntityIdentifier{Value: device.config.Key, Type: "CONFIGURED_CAMERA_KEY", Namespace: "configured-camera-key", Issuer: string(device.config.Source.ID), Role: "MANAGEMENT_TARGET", SourceSystemID: device.config.Source.ID, Deployment: device.config.Source.Deployment, Source: &ref})
	if camera.SerialNumber != "" {
		camera.Identifiers = append(camera.Identifiers, domain.EntityIdentifier{Value: camera.SerialNumber, Type: "SERIAL_NUMBER", Namespace: "camera-serial", Issuer: firstNonEmpty(camera.Manufacturer, string(device.config.Source.ID)), Role: "DEVICE_SERIAL", SourceSystemID: device.config.Source.ID, Deployment: device.config.Source.Deployment, Source: &ref})
	}
	if err := camera.Validate(); err != nil {
		return domain.Camera{}, adapters.NewError(adapters.ErrorNormalization, "normalize ONVIF camera", err)
	}
	return camera, nil
}

func (a *Adapter) ReadCameraProfiles(ctx context.Context, id domain.CameraID) ([]domain.CameraProfile, error) {
	device, ok := a.devices[id]
	if !ok {
		return nil, domain.NewError(domain.ErrorNotFound, "read camera profiles", "camera", nil)
	}
	endpoints, err := device.client.getCapabilities(ctx)
	if err != nil {
		return nil, err
	}
	if endpoints.Media == "" {
		return []domain.CameraProfile{}, nil
	}
	profiles, err := device.client.getProfiles(ctx, endpoints.Media)
	if err != nil {
		return nil, err
	}
	result := make([]domain.CameraProfile, 0, len(profiles))
	for _, p := range profiles {
		if p.Token == "" {
			return nil, adapters.NewError(adapters.ErrorNormalization, "normalize ONVIF media profile", errors.New("source profile token is missing"))
		}
		ref := sourceReference(device, "media-profile", "GetProfiles", a.now().UTC())
		profileID := domain.CameraProfileID("camprof_" + hash(string(id)+"\x00"+p.Token))
		profile := domain.CameraProfile{ID: profileID, CameraID: id, Name: clean(p.Name), VideoEncoding: clean(p.Encoding), Sources: []domain.SourceReference{ref}, Identifiers: []domain.EntityIdentifier{{Value: p.Token, Type: "SOURCE_PROFILE_TOKEN", Namespace: "onvif-profile-token", Issuer: string(device.config.Source.ID), Role: "MEDIA_PROFILE", SourceSystemID: device.config.Source.ID, Deployment: device.config.Source.Deployment, Source: &ref}}}
		if p.Width > 0 && p.Height > 0 {
			profile.Resolution = &domain.CameraResolution{Width: p.Width, Height: p.Height}
		}
		if p.FrameRate > 0 {
			profile.FrameRate = &p.FrameRate
		}
		if err := profile.Validate(); err != nil {
			return nil, adapters.NewError(adapters.ErrorNormalization, "normalize ONVIF media profile", err)
		}
		result = append(result, profile)
	}
	return result, nil
}

func (a *Adapter) ReadCameraCapabilities(ctx context.Context, id domain.CameraID) ([]domain.CameraCapability, error) {
	device, ok := a.devices[id]
	if !ok {
		return nil, domain.NewError(domain.ErrorNotFound, "read camera capabilities", "camera", nil)
	}
	if _, err := device.client.getDeviceInformation(ctx); err != nil {
		return nil, err
	}
	now := a.now().UTC()
	endpoints, err := device.client.getCapabilities(ctx)
	result := make([]domain.CameraCapability, 0, 5)
	add := func(feature domain.CameraFeature, support, read domain.CapabilityState, limitation string) {
		ref := sourceReference(device, "device-capability", "GetCapabilities", now)
		capability := domain.CameraCapability{CameraID: id, Feature: feature, DeviceSupport: support, ReadSupport: read, EvaluatedAt: now, Sources: []domain.SourceReference{ref}}
		if limitation != "" {
			capability.Limitations = []string{limitation}
		}
		result = append(result, capability)
	}
	add(domain.CameraFeatureDeviceManagement, domain.CapabilitySupported, domain.CapabilitySupported, "Only device information and capability discovery are implemented as reads.")
	if err != nil {
		for _, feature := range []domain.CameraFeature{domain.CameraFeatureMedia, domain.CameraFeaturePTZ, domain.CameraFeatureEvents, domain.CameraFeatureImaging} {
			add(feature, domain.CapabilityUnknown, domain.CapabilityTemporarilyUnavailable, "ONVIF service capability query was unavailable.")
		}
		return result, nil
	}
	for _, item := range []struct {
		feature  domain.CameraFeature
		endpoint string
	}{{domain.CameraFeatureMedia, endpoints.Media}, {domain.CameraFeaturePTZ, endpoints.PTZ}, {domain.CameraFeatureEvents, endpoints.Events}, {domain.CameraFeatureImaging, endpoints.Imaging}} {
		if item.endpoint == "" {
			add(item.feature, domain.CapabilityUnsupported, domain.CapabilityUnsupported, "")
			continue
		}
		read := domain.CapabilityUnsupported
		limitation := "Device reports this service; no corresponding middleware read operation is implemented in this phase."
		if item.feature == domain.CameraFeatureMedia {
			if _, profileErr := device.client.getProfiles(ctx, endpoints.Media); profileErr != nil {
				read = domain.CapabilityTemporarilyUnavailable
				limitation = "Device advertises media profiles but the read could not be validated."
			} else {
				read = domain.CapabilitySupported
				limitation = "Media profiles can be read; stream URIs and media are not exposed."
			}
		}
		add(item.feature, domain.CapabilitySupported, read, limitation)
	}
	return result, nil
}

func canonicalCameraID(source domain.SourceSystem, key string) domain.CameraID {
	return domain.CameraID("cam_" + hash(string(source.ID)+"\x00"+source.Deployment+"\x00"+key))
}
func hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:16])
}
func clean(value string) string { return strings.TrimSpace(value) }
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return "unknown"
}
func sourceReference(device configuredDevice, kind, path string, at time.Time) domain.SourceReference {
	at = at.UTC()
	id := domain.SourceReferenceID("sr_" + hash(string(device.id)+"\x00"+kind+"\x00"+at.Format(time.RFC3339Nano)))
	return domain.SourceReference{ID: id, SourceSystemID: device.config.Source.ID, SourceLocalID: device.config.Key, Namespace: "configured-camera-key", SourceRecordID: device.config.Key, SourceFieldPath: path, ObservedAt: &at, ReceivedAt: &at}
}
