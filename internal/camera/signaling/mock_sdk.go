package cameralink

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

// Capability evidence is deliberately kept separate. Hardware claims never
// imply that an SDK exposes a capability, and neither set changes the agent's
// requirements for a selected test.
type capabilityEvidence string

const (
	capabilityUnknown capabilityEvidence = "unknown"
	capabilityClaimed capabilityEvidence = "supplier_claim"
)

type mockHardwareCapabilities struct {
	VideoH264 capabilityEvidence `json:"video_h264"`
	CPU       string             `json:"cpu,omitempty"`
}

type mockSDKCapabilities struct {
	EncodedVideo bool       `json:"encoded_video"`
	Codec        videoCodec `json:"codec,omitempty"`
}

type agentMediaRequirements struct {
	EncodedVideo bool       `json:"encoded_video"`
	Codec        videoCodec `json:"codec"`
}

type mockSDKProfile struct {
	ID           string
	Manufacturer string
	Model        string
	Hardware     mockHardwareCapabilities
	SDK          mockSDKCapabilities
	Required     agentMediaRequirements
}

var mockSDKProfiles = map[string]mockSDKProfile{
	"generic-linux": {
		ID: "generic-linux", Manufacturer: "unspecified", Model: "generic Linux camera",
		Hardware: mockHardwareCapabilities{VideoH264: capabilityUnknown},
		SDK:      mockSDKCapabilities{EncodedVideo: true, Codec: videoCodecH264},
		Required: agentMediaRequirements{EncodedVideo: true, Codec: videoCodecH264},
	},
	"leekgovision-lkg-ipgc4653-reference": {
		ID: "leekgovision-lkg-ipgc4653-reference", Manufacturer: "LEEKGOVISION", Model: "LKG-IPGC4653 (illustrative reference)",
		Hardware: mockHardwareCapabilities{VideoH264: capabilityClaimed, CPU: "Hi3516CV610 / Cortex-A7 MP2 claim; ARMv7-A inference"},
		SDK:      mockSDKCapabilities{EncodedVideo: true, Codec: videoCodecH264},
		Required: agentMediaRequirements{EncodedVideo: true, Codec: videoCodecH264},
	},
}

type mockSDKStatus struct {
	ProfileID     string `json:"profile_id"`
	Initialized   bool   `json:"initialized"`
	EncoderActive bool   `json:"encoder_active"`
	Shutdown      bool   `json:"shutdown"`
}

type mockSDKFault string

const (
	mockFaultNone                mockSDKFault = ""
	mockFaultInitialize          mockSDKFault = "initialize-failure"
	mockFaultEncoderStartupStall mockSDKFault = "encoder-startup-stall"
	mockFaultMissingKeyframes    mockSDKFault = "missing-keyframes"
	mockFaultTimestampJump       mockSDKFault = "timestamp-discontinuity"
)

type sdkAccessUnit struct {
	Data          []byte
	Timestamp     uint64
	Timebase      mediaTimebase
	KeyFrame      bool
	Discontinuity bool
	release       func()
	releaseOnce   sync.Once
}

func (u *sdkAccessUnit) Release() {
	if u == nil {
		return
	}
	u.releaseOnce.Do(func() {
		if u.release != nil {
			u.release()
		}
		u.Data = nil
	})
}

type sdkEncoder interface {
	Read(context.Context) (*sdkAccessUnit, error)
	Stop() error
}

// cameraSDKLifecycle is private to the agent. It models a device-lifetime SDK
// and a separately created stream-lifetime encoder session.
type cameraSDKLifecycle interface {
	Initialize(context.Context) error
	Capabilities() mockSDKCapabilities
	Status() mockSDKStatus
	StartEncoder(context.Context) (sdkEncoder, error)
	Shutdown(context.Context) error
}

type mockSDKMediaFactory func() encodedVideoSource

type mockCameraSDK struct {
	mu       sync.Mutex
	profile  mockSDKProfile
	fault    mockSDKFault
	newMedia mockSDKMediaFactory
	started  bool
	closed   bool
	encoder  *mockSDKEncoderSession
	initN    int
	stopN    int
	initializedCh chan struct{}
}

func newMockCameraSDK(profileID, faultName string, newMedia mockSDKMediaFactory) (*mockCameraSDK, error) {
	if profileID == "" {
		profileID = "generic-linux"
	}
	profile, ok := mockSDKProfiles[profileID]
	if !ok {
		return nil, fmt.Errorf("unknown mock SDK profile %q", profileID)
	}
	fault := mockSDKFault(faultName)
	switch fault {
	case mockFaultNone, mockFaultInitialize, mockFaultEncoderStartupStall, mockFaultMissingKeyframes, mockFaultTimestampJump:
	default:
		return nil, fmt.Errorf("unknown mock SDK fault %q", faultName)
	}
	if newMedia == nil {
		return nil, errors.New("mock SDK media factory is unavailable")
	}
	return &mockCameraSDK{profile: profile, fault: fault, newMedia: newMedia, initializedCh: make(chan struct{})}, nil
}

func newMockSDKMediaFactory(width, height, fps int, command mediaCommandFactory) mockSDKMediaFactory {
	return func() encodedVideoSource { return newSyntheticH264Source(width, height, fps, command) }
}

func (s *mockCameraSDK) Initialize(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("mock SDK is shut down")
	}
	if s.started {
		return nil
	}
	if s.fault == mockFaultInitialize {
		return errors.New("mock SDK initialization failed")
	}
	s.initN++
	s.started = true
	close(s.initializedCh)
	return nil
}

func (s *mockCameraSDK) Capabilities() mockSDKCapabilities { return s.profile.SDK }

func (s *mockCameraSDK) Status() mockSDKStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return mockSDKStatus{ProfileID: s.profile.ID, Initialized: s.started, EncoderActive: s.encoder != nil, Shutdown: s.closed}
}

func (s *mockCameraSDK) VideoFormat(width, height, fps int) videoFormat {
	return videoFormat{Codec: videoCodecH264, Profile: h264ProfileLevelID, SDPFmtpLine: h264SDPFmtpLine,
		ClockRate: 90000, Width: width, Height: height, NominalDuration: time.Second / time.Duration(max(fps, 1))}
}

func (s *mockCameraSDK) StartEncoder(ctx context.Context) (sdkEncoder, error) {
	s.mu.Lock()
	if !s.started || s.closed {
		s.mu.Unlock()
		return nil, errors.New("mock SDK is not initialized")
	}
	if s.encoder != nil {
		s.mu.Unlock()
		return nil, errors.New("mock SDK encoder is already active")
	}
	if s.fault == mockFaultEncoderStartupStall {
		s.mu.Unlock()
		<-ctx.Done()
		return nil, ctx.Err()
	}
	session := &mockSDKEncoderSession{owner: s, source: s.newMedia(), fault: s.fault}
	s.encoder = session
	s.mu.Unlock()
	if err := session.source.Open(ctx); err != nil {
		_ = session.Stop()
		return nil, err
	}
	s.mu.Lock()
	active := !s.closed && s.encoder == session
	s.mu.Unlock()
	if !active {
		_ = session.Stop()
		return nil, errors.New("mock SDK shut down during encoder startup")
	}
	return session, nil
}

func (s *mockCameraSDK) Shutdown(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	encoder := s.encoder
	s.mu.Unlock()
	if encoder != nil {
		if err := encoder.Stop(); err != nil {
			return err
		}
	}
	return nil
}

type mockSDKEncoderSession struct {
	mu                      sync.Mutex
	owner                   *mockCameraSDK
	source                  encodedVideoSource
	fault                   mockSDKFault
	closed                  bool
	readN                   uint64
	leased                  bool
	releaseN                uint64
	missingKeyframeInjected bool
}

func (e *mockSDKEncoderSession) Read(ctx context.Context) (*sdkAccessUnit, error) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil, io.EOF
	}
	if e.leased {
		e.mu.Unlock()
		return nil, errors.New("mock SDK buffer read before prior buffer release")
	}
	e.mu.Unlock()
	unit, err := e.source.Read(ctx)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		unit.Release()
		return nil, context.Canceled
	}
	e.readN++
	if e.fault == mockFaultMissingKeyframes && unit.KeyFrame && !e.missingKeyframeInjected {
		unit.KeyFrame = false
		e.missingKeyframeInjected = true
	}
	if e.fault == mockFaultTimestampJump && e.readN == 3 {
		unit.Timestamp = 0
		unit.Discontinuity = true
	}
	e.leased = true
	e.mu.Unlock()
	return &sdkAccessUnit{Data: unit.Data, Timestamp: unit.Timestamp, Timebase: unit.Timebase,
		KeyFrame: unit.KeyFrame, Discontinuity: unit.Discontinuity, release: func() {
			unit.Release()
			e.mu.Lock()
			e.leased = false
			e.releaseN++
			e.mu.Unlock()
		}}, nil
}

func (e *mockSDKEncoderSession) Stop() error {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil
	}
	e.closed = true
	e.mu.Unlock()
	err := e.source.Close()
	e.owner.mu.Lock()
	if e.owner.encoder == e {
		e.owner.encoder = nil
		e.owner.stopN++
	}
	e.owner.mu.Unlock()
	return err
}

type mockSDKVideoSource struct {
	sdk     cameraSDKLifecycle
	format  videoFormat
	mu      sync.Mutex
	encoder sdkEncoder
	closed  bool
}

func newMockSDKVideoSource(sdk cameraSDKLifecycle, format videoFormat) *mockSDKVideoSource {
	return &mockSDKVideoSource{sdk: sdk, format: format}
}

func (s *mockSDKVideoSource) Format() videoFormat { return s.format }

func (s *mockSDKVideoSource) Open(ctx context.Context) error {
	s.mu.Lock()
	if s.encoder != nil || s.closed {
		s.mu.Unlock()
		return errors.New("mock SDK source cannot be opened in its current state")
	}
	s.mu.Unlock()
	encoder, err := s.sdk.StartEncoder(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed || ctx.Err() != nil {
		s.mu.Unlock()
		_ = encoder.Stop()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("mock SDK source closed during startup")
	}
	s.encoder = encoder
	s.mu.Unlock()
	return nil
}

func (s *mockSDKVideoSource) Read(ctx context.Context) (*encodedAccessUnit, error) {
	s.mu.Lock()
	encoder, closed := s.encoder, s.closed
	s.mu.Unlock()
	if encoder == nil || closed {
		return nil, errors.New("mock SDK source is not open")
	}
	unit, err := encoder.Read(ctx)
	if err != nil || unit == nil {
		return nil, err
	}
	return &encodedAccessUnit{Data: unit.Data, Timestamp: unit.Timestamp, Timebase: unit.Timebase,
		KeyFrame: unit.KeyFrame, Discontinuity: unit.Discontinuity, release: unit.Release}, nil
}

func (s *mockSDKVideoSource) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	encoder := s.encoder
	s.encoder = nil
	s.mu.Unlock()
	if encoder != nil {
		return encoder.Stop()
	}
	return nil
}
