package cameras

import (
	"context"
	"errors"
	"testing"

	"isp_management_abstraction/internal/domain"
)

type cameraStub struct {
	items []domain.Camera
	err   error
}

func (s cameraStub) ListCameras(context.Context) ([]domain.Camera, error) { return s.items, s.err }
func (s cameraStub) ReadCamera(_ context.Context, id domain.CameraID) (domain.Camera, error) {
	for _, v := range s.items {
		if v.ID == id {
			return v, nil
		}
	}
	return domain.Camera{}, domain.NewError(domain.ErrorNotFound, "read", "camera", nil)
}
func (cameraStub) ReadCameraProfiles(context.Context, domain.CameraID) ([]domain.CameraProfile, error) {
	return nil, nil
}
func (cameraStub) ReadCameraCapabilities(context.Context, domain.CameraID) ([]domain.CameraCapability, error) {
	return nil, nil
}

func TestCompositeProviderPreservesAvailableCameraWhenOneSourceFails(t *testing.T) {
	static := cameraStub{items: []domain.Camera{{ID: "TM-CAM-0004"}}}
	unavailable := cameraStub{err: errors.New("test source unavailable")}
	provider, err := NewCompositeProvider(static, unavailable)
	if err != nil {
		t.Fatal(err)
	}
	items, err := provider.ListCameras(context.Background())
	if len(items) != 1 || items[0].ID != "TM-CAM-0004" {
		t.Fatalf("available inventory=%+v", items)
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrorPartial {
		t.Fatalf("want partial source error, got %v", err)
	}
}
