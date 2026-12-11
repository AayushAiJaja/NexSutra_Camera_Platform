package virtualcamera

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"isp_management_abstraction/internal/domain"
)

// Catalog is an explicit lab camera fixture. It contains no subscriber or CPE
// relationship; assignment remains in the existing media configuration.
type Catalog struct {
	CameraID, Model string
	ProfileID       domain.CameraProfileID
	entries         []Entry
}

// Entry is one static camera/profile pair used by isolated platform fixtures.
// It intentionally contains no credentials, media paths, or subscriber data.
type Entry struct {
	CameraID  string
	Model     string
	ProfileID string
}

func NewCatalog(cameraID, model, profileID string) *Catalog {
	if cameraID == "" {
		cameraID = "TM-CAM-0004"
	}
	if model == "" {
		model = "TechMind Virtual Wi-Fi Camera"
	}
	if profileID == "" {
		profileID = "camprof_tm_virtual_main"
	}
	return &Catalog{CameraID: cameraID, Model: model, ProfileID: domain.CameraProfileID(profileID)}
}

// NewCatalogEntries builds a read-only catalog for multiple configured camera
// fixtures. Duplicate camera IDs are rejected because they would make reads
// and control routing ambiguous.
func NewCatalogEntries(entries []Entry) (*Catalog, error) {
	if len(entries) == 0 {
		return nil, errors.New("at least one virtual camera catalog entry is required")
	}
	seen := make(map[string]bool, len(entries))
	copyEntries := make([]Entry, len(entries))
	for i, entry := range entries {
		entry.CameraID = strings.TrimSpace(entry.CameraID)
		entry.Model = strings.TrimSpace(entry.Model)
		entry.ProfileID = strings.TrimSpace(entry.ProfileID)
		if err := domain.CameraID(entry.CameraID).Validate(); err != nil {
			return nil, fmt.Errorf("virtual camera catalog entry %d has invalid camera ID", i)
		}
		if err := domain.CameraProfileID(entry.ProfileID).Validate(); err != nil {
			return nil, fmt.Errorf("virtual camera catalog entry %d has invalid profile ID", i)
		}
		if entry.Model == "" {
			return nil, fmt.Errorf("virtual camera catalog entry %d requires a model", i)
		}
		if seen[entry.CameraID] {
			return nil, fmt.Errorf("duplicate virtual camera catalog ID %q", entry.CameraID)
		}
		seen[entry.CameraID] = true
		copyEntries[i] = entry
	}
	return &Catalog{entries: copyEntries}, nil
}

func (c *Catalog) configuredEntries() []Entry {
	if c.entries != nil {
		return c.entries
	}
	return []Entry{{CameraID: c.CameraID, Model: c.Model, ProfileID: string(c.ProfileID)}}
}

func (c *Catalog) ListCameras(ctx context.Context) ([]domain.Camera, error) {
	entries := c.configuredEntries()
	items := make([]domain.Camera, 0, len(entries))
	for _, entry := range entries {
		item, err := c.ReadCamera(ctx, domain.CameraID(entry.CameraID))
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (c *Catalog) entry(id domain.CameraID) (Entry, bool) {
	for _, entry := range c.configuredEntries() {
		if id == domain.CameraID(entry.CameraID) {
			return entry, true
		}
	}
	return Entry{}, false
}

func (c *Catalog) ReadCamera(_ context.Context, id domain.CameraID) (domain.Camera, error) {
	entry, ok := c.entry(id)
	if !ok {
		return domain.Camera{}, domain.NewError(domain.ErrorNotFound, "read virtual camera", "camera", nil)
	}
	now := time.Now().UTC()
	ref := domain.SourceReference{ID: domain.SourceReferenceID("sr_virtual_camera_agent_" + string(id)), SourceSystemID: "virtual_camera_agent", SourceLocalID: string(id), Namespace: "camera-agent", SourceRecordID: string(id)}
	return domain.Camera{ID: id, DisplayName: entry.Model, Manufacturer: "TechMind Lab", Model: entry.Model, Status: domain.CameraStatus{ManagementState: domain.CameraManagementUnknown, Availability: domain.DataUnknown}, Sources: []domain.SourceReference{ref}, CreatedAt: now, UpdatedAt: now}, nil
}
func (c *Catalog) ReadCameraProfiles(_ context.Context, id domain.CameraID) ([]domain.CameraProfile, error) {
	entry, ok := c.entry(id)
	if !ok {
		return nil, domain.NewError(domain.ErrorNotFound, "read virtual camera profiles", "camera", nil)
	}
	fps := 15.0
	return []domain.CameraProfile{{ID: domain.CameraProfileID(entry.ProfileID), CameraID: id, Name: "main", VideoEncoding: "VP8", Resolution: &domain.CameraResolution{Width: 640, Height: 360}, FrameRate: &fps}}, nil
}
func (c *Catalog) ReadCameraCapabilities(_ context.Context, id domain.CameraID) ([]domain.CameraCapability, error) {
	if _, ok := c.entry(id); !ok {
		return nil, domain.NewError(domain.ErrorNotFound, "read virtual camera capabilities", "camera", nil)
	}
	now := time.Now().UTC()
	caps := []domain.CameraCapability{}
	for _, f := range []domain.CameraFeature{domain.CameraFeatureDeviceManagement, domain.CameraFeatureMedia} {
		caps = append(caps, domain.CameraCapability{CameraID: id, Feature: f, DeviceSupport: domain.CapabilitySupported, ReadSupport: domain.CapabilitySupported, EvaluatedAt: now})
	}
	for _, f := range []domain.CameraFeature{domain.CameraFeaturePTZ, domain.CameraFeatureEvents, domain.CameraFeatureImaging} {
		caps = append(caps, domain.CameraCapability{CameraID: id, Feature: f, DeviceSupport: domain.CapabilityUnsupported, ReadSupport: domain.CapabilityUnsupported, EvaluatedAt: now})
	}
	return caps, nil
}
