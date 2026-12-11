package cameras

import (
	"context"
	"errors"
	"fmt"

	"isp_management_abstraction/internal/adapters"
	"isp_management_abstraction/internal/domain"
)

type Provider interface{ adapters.CameraReader }

// CompositeProvider joins independent camera sources by canonical ID. It does
// not infer ownership or overwrite one provider's metadata with another.
type CompositeProvider struct{ providers []Provider }

func NewCompositeProvider(providers ...Provider) (Provider, error) {
	if len(providers) == 0 {
		return nil, errors.New("at least one camera provider is required")
	}
	for _, p := range providers {
		if p == nil {
			return nil, errors.New("camera provider must not be nil")
		}
	}
	return &CompositeProvider{providers: providers}, nil
}
func (p *CompositeProvider) ListCameras(ctx context.Context) ([]domain.Camera, error) {
	items := make([]domain.Camera, 0)
	seen := map[domain.CameraID]bool{}
	var failures int
	for _, provider := range p.providers {
		batch, err := provider.ListCameras(ctx)
		if err != nil {
			failures++
			continue
		}
		for _, item := range batch {
			if seen[item.ID] {
				return nil, domain.NewError(domain.ErrorConflict, "list cameras", "camera", errors.New("canonical camera ID collision across sources"))
			}
			seen[item.ID] = true
			items = append(items, item)
		}
	}
	if failures > 0 {
		if len(items) == 0 {
			return nil, domain.NewError(domain.ErrorUnavailable, "list cameras", "camera inventory", errors.New("all configured camera sources are unavailable"))
		}
		return items, domain.NewError(domain.ErrorPartial, "list cameras", "camera inventory", fmt.Errorf("%d configured camera source(s) unavailable", failures))
	}
	return items, nil
}
func (p *CompositeProvider) providerFor(ctx context.Context, id domain.CameraID) (Provider, error) {
	for _, provider := range p.providers {
		_, err := provider.ReadCamera(ctx, id)
		if err == nil {
			return provider, nil
		}
		var domainErr *domain.DomainError
		if !errors.As(err, &domainErr) || domainErr.Code != domain.ErrorNotFound {
			return nil, err
		}
	}
	return nil, domain.NewError(domain.ErrorNotFound, "read camera", "camera", nil)
}
func (p *CompositeProvider) ReadCamera(ctx context.Context, id domain.CameraID) (domain.Camera, error) {
	provider, err := p.providerFor(ctx, id)
	if err != nil {
		return domain.Camera{}, err
	}
	return provider.ReadCamera(ctx, id)
}
func (p *CompositeProvider) ReadCameraProfiles(ctx context.Context, id domain.CameraID) ([]domain.CameraProfile, error) {
	provider, err := p.providerFor(ctx, id)
	if err != nil {
		return nil, err
	}
	return provider.ReadCameraProfiles(ctx, id)
}
func (p *CompositeProvider) ReadCameraCapabilities(ctx context.Context, id domain.CameraID) ([]domain.CameraCapability, error) {
	provider, err := p.providerFor(ctx, id)
	if err != nil {
		return nil, err
	}
	return provider.ReadCameraCapabilities(ctx, id)
}

type Service struct{ provider Provider }

func NewService(provider Provider) (*Service, error) {
	if provider == nil {
		return nil, errors.New("camera reader is required")
	}
	return &Service{provider: provider}, nil
}

func (s *Service) List(ctx context.Context) ([]domain.Camera, error) {
	return s.provider.ListCameras(ctx)
}
func (s *Service) Get(ctx context.Context, id domain.CameraID) (domain.Camera, error) {
	if err := id.Validate(); err != nil {
		return domain.Camera{}, err
	}
	return s.provider.ReadCamera(ctx, id)
}
func (s *Service) Profiles(ctx context.Context, id domain.CameraID) ([]domain.CameraProfile, error) {
	if err := id.Validate(); err != nil {
		return nil, err
	}
	return s.provider.ReadCameraProfiles(ctx, id)
}
func (s *Service) Capabilities(ctx context.Context, id domain.CameraID) ([]domain.CameraCapability, error) {
	if err := id.Validate(); err != nil {
		return nil, err
	}
	return s.provider.ReadCameraCapabilities(ctx, id)
}
