package cameralink

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4/pkg/media"
)

type mockH264Source struct {
	units  []*encodedAccessUnit
	closed atomic.Int32
}

type blockingMockOpenSource struct {
	started chan struct{}
	closed  chan struct{}
	once    atomic.Bool
}

type blockingMockReadSource struct {
	started chan struct{}
	closed  chan struct{}
	once    sync.Once
}

func (*blockingMockReadSource) Format() videoFormat        { return (&mockH264Source{}).Format() }
func (*blockingMockReadSource) Open(context.Context) error { return nil }
func (s *blockingMockReadSource) Read(ctx context.Context) (*encodedAccessUnit, error) {
	s.once.Do(func() { close(s.started) })
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.closed:
		return nil, context.Canceled
	}
}
func (s *blockingMockReadSource) Close() error {
	select {
	case <-s.closed:
	default:
		close(s.closed)
	}
	return nil
}

func (*blockingMockOpenSource) Format() videoFormat { return (&mockH264Source{}).Format() }
func (s *blockingMockOpenSource) Open(ctx context.Context) error {
	close(s.started)
	select {
	case <-s.closed:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (*blockingMockOpenSource) Read(context.Context) (*encodedAccessUnit, error) {
	return nil, io.EOF
}
func (s *blockingMockOpenSource) Close() error {
	if s.once.CompareAndSwap(false, true) {
		close(s.closed)
	}
	return nil
}

func newMockH264Source(units ...*encodedAccessUnit) *mockH264Source {
	return &mockH264Source{units: units}
}

func (*mockH264Source) Format() videoFormat {
	return videoFormat{Codec: videoCodecH264, Profile: h264ProfileLevelID, SDPFmtpLine: h264SDPFmtpLine,
		ClockRate: 90000, Width: 640, Height: 360, NominalDuration: time.Second / 15}
}
func (*mockH264Source) Open(context.Context) error { return nil }
func (s *mockH264Source) Read(ctx context.Context) (*encodedAccessUnit, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(s.units) == 0 {
		return nil, io.EOF
	}
	unit := s.units[0]
	s.units = s.units[1:]
	return unit, nil
}
func (s *mockH264Source) Close() error { s.closed.Add(1); return nil }

func mockAccessUnit(timestamp uint64, keyframe bool, released *atomic.Int32) *encodedAccessUnit {
	return &encodedAccessUnit{Data: []byte{0, 0, 0, 1, 0x65}, Timestamp: timestamp,
		Timebase: mediaTimebase{Numerator: 1, Denominator: 15}, KeyFrame: keyframe,
		release: func() { released.Add(1) }}
}

func TestMockSDKProfilesSeparateHardwareSDKAndAgentCapabilities(t *testing.T) {
	for _, id := range []string{"generic-linux", "leekgovision-lkg-ipgc4653-reference"} {
		t.Run(id, func(t *testing.T) {
			var releases atomic.Int32
			sdk, err := newMockCameraSDK(id, "", func() encodedVideoSource {
				return newMockH264Source(mockAccessUnit(0, true, &releases))
			})
			if err != nil {
				t.Fatal(err)
			}
			if sdk.profile.ID != id || !sdk.Capabilities().EncodedVideo || sdk.Capabilities().Codec != videoCodecH264 {
				t.Fatalf("profile/sdk capability mismatch: %+v / %+v", sdk.profile, sdk.Capabilities())
			}
			if !sdk.profile.Required.EncodedVideo || sdk.profile.Required.Codec != videoCodecH264 {
				t.Fatalf("agent requirement missing: %+v", sdk.profile.Required)
			}
			if id == "generic-linux" && sdk.profile.Hardware.VideoH264 != capabilityUnknown {
				t.Fatalf("generic hardware must remain unknown, got %q", sdk.profile.Hardware.VideoH264)
			}
			if id == "leekgovision-lkg-ipgc4653-reference" && sdk.profile.Hardware.VideoH264 != capabilityClaimed {
				t.Fatalf("reference hardware evidence must remain a supplier claim, got %q", sdk.profile.Hardware.VideoH264)
			}
			if got := sdk.VideoFormat(640, 360, 15); got.Codec != videoCodecH264 || got.SDPFmtpLine != h264SDPFmtpLine {
				t.Fatalf("profile changed common media path: %+v", got)
			}
			if err := sdk.Initialize(context.Background()); err != nil {
				t.Fatal(err)
			}
			encoder, err := sdk.StartEncoder(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			unit, err := encoder.Read(context.Background())
			if err != nil || unit == nil || !unit.KeyFrame || len(unit.Data) == 0 {
				t.Fatalf("profile failed common encoded-video path: unit=%+v err=%v", unit, err)
			}
			unit.Release()
			if err := encoder.Stop(); err != nil || releases.Load() != 1 {
				t.Fatalf("profile encoder cleanup err=%v releases=%d", err, releases.Load())
			}
		})
	}
}

func TestMockSDKDeviceAndEncoderLifetimesAreIndependent(t *testing.T) {
	var made atomic.Int32
	sdk, err := newMockCameraSDK("generic-linux", "", func() encodedVideoSource {
		made.Add(1)
		return newMockH264Source()
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := sdk.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := sdk.Initialize(context.Background()); err != nil || sdk.initN != 1 {
		t.Fatalf("idempotent initialization count=%d err=%v", sdk.initN, err)
	}
	for range 2 {
		encoder, err := sdk.StartEncoder(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if err := encoder.Stop(); err != nil {
			t.Fatal(err)
		}
	}
	if made.Load() != 2 || sdk.stopN != 2 || sdk.Status().Initialized != true || sdk.Status().EncoderActive {
		t.Fatalf("SDK/device lifecycle not independent: made=%d stops=%d status=%+v", made.Load(), sdk.stopN, sdk.Status())
	}
	if err := sdk.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !sdk.Status().Shutdown {
		t.Fatal("device SDK did not shut down")
	}
	if err := sdk.Initialize(context.Background()); err == nil {
		t.Fatal("shut down SDK accepted initialization")
	}
}

func TestMockSDKShutdownSerializesWithEncoderStartup(t *testing.T) {
	mediaSource := &blockingMockOpenSource{started: make(chan struct{}), closed: make(chan struct{})}
	sdk, err := newMockCameraSDK("generic-linux", "", func() encodedVideoSource { return mediaSource })
	if err != nil {
		t.Fatal(err)
	}
	if err := sdk.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	started := make(chan error, 1)
	go func() {
		_, startErr := sdk.StartEncoder(context.Background())
		started <- startErr
	}()
	select {
	case <-mediaSource.started:
	case <-time.After(time.Second):
		t.Fatal("encoder did not enter source startup")
	}
	if err := sdk.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-started:
		if err == nil {
			t.Fatal("encoder startup succeeded after SDK shutdown")
		}
	case <-time.After(time.Second):
		t.Fatal("encoder startup did not finish after shutdown")
	}
	if status := sdk.Status(); !status.Shutdown || status.EncoderActive {
		t.Fatalf("SDK leaked an encoder after shutdown: %+v", status)
	}
}

func TestMockSDKProfilesDeliverH264ThroughAgentPipeline(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg with libx264 is required for the mock SDK H.264 integration test")
	}
	for _, profileID := range []string{"generic-linux", "leekgovision-lkg-ipgc4653-reference"} {
		t.Run(profileID, func(t *testing.T) {
			agent, err := NewAgent(AgentConfig{
				CameraID: "mock-camera", Token: "local-test-token", SignalingURL: "ws://127.0.0.1:1/session",
				Environment: "development", AllowInsecureDevelopment: true, VideoSource: "mock-sdk", VideoCodec: "h264",
				MockSDKProfile: profileID, OutputWidth: 320, OutputHeight: 240, OutputFPS: 15,
			})
			if err != nil {
				t.Fatal("construct unified agent:", err)
			}
			sdk := agent.deviceSDK
			if err := sdk.Initialize(context.Background()); err != nil {
				t.Fatal("initialize agent SDK:", err)
			}
			source := agent.videoSourceFactory()
			t.Cleanup(func() {
				_ = source.Close()
				_ = sdk.Shutdown(context.Background())
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := source.Open(ctx); err != nil {
				t.Fatal("open agent video source:", err)
			}
			var samples []media.Sample
			ready := make(chan error, 1)
			err = consumeEncodedVideo(ctx, source, source.Format(), func(sample media.Sample) error {
				samples = append(samples, media.Sample{Data: append([]byte(nil), sample.Data...), Duration: sample.Duration})
				cancel()
				return nil
			}, func(err error) { ready <- err })
			if err != nil {
				t.Fatal("consume agent H.264 source:", err)
			}
			if len(samples) != 1 {
				t.Fatalf("Pion sample writer received %d H.264 samples", len(samples))
			}
			select {
			case err := <-ready:
				if err != nil {
					t.Fatalf("agent source readiness failed: %v", err)
				}
			default:
				t.Fatal("agent source did not signal first-frame readiness")
			}
			if samples[0].Duration <= 0 {
				t.Fatalf("Pion sample duration=%s", samples[0].Duration)
			}
			for _, nalHeader := range [][]byte{{0, 0, 0, 1, 0x67}, {0, 0, 0, 1, 0x68}, {0, 0, 0, 1, 0x65}} {
				if !bytes.Contains(samples[0].Data, nalHeader) {
					t.Fatalf("%s mock SDK keyframe omitted SPS/PPS/IDR marker %x", profileID, nalHeader)
				}
			}
			if err := source.Close(); err != nil {
				t.Fatal("close agent video source:", err)
			}
			if err := sdk.Shutdown(context.Background()); err != nil {
				t.Fatal("shutdown agent SDK:", err)
			}
		})
	}
}

func TestMockSDKMissingInitialH264KeyframeRecoversAtPeriodicIDR(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg with libx264 is required for keyframe recovery")
	}
	agent, err := NewAgent(AgentConfig{
		CameraID: "mock-camera", Token: "local-test-token", SignalingURL: "ws://127.0.0.1:1/session",
		Environment: "development", AllowInsecureDevelopment: true, VideoSource: "mock-sdk", VideoCodec: "h264",
		MockSDKFault: string(mockFaultMissingKeyframes), OutputWidth: 320, OutputHeight: 240, OutputFPS: 15,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.deviceSDK.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	source := agent.videoSourceFactory()
	t.Cleanup(func() {
		_ = source.Close()
		_ = agent.deviceSDK.Shutdown(context.Background())
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := source.Open(ctx); err != nil {
		t.Fatal(err)
	}
	var samples []media.Sample
	ready := make(chan error, 1)
	err = consumeEncodedVideo(ctx, source, source.Format(), func(sample media.Sample) error {
		samples = append(samples, media.Sample{Data: append([]byte(nil), sample.Data...), Duration: sample.Duration})
		cancel()
		return nil
	}, func(err error) { ready <- err })
	if err != nil || len(samples) != 1 {
		t.Fatalf("periodic IDR recovery err=%v samples=%d", err, len(samples))
	}
	select {
	case err := <-ready:
		if err != nil {
			t.Fatalf("recovered frame readiness=%v", err)
		}
	default:
		t.Fatal("stream did not become ready at periodic IDR")
	}
	if !bytes.Contains(samples[0].Data, []byte{0, 0, 0, 1, 0x65}) {
		t.Fatal("recovered output was not an IDR access unit")
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}
	if err := agent.deviceSDK.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestMockSDKInitializationFailureIsFatalAndExplicit(t *testing.T) {
	agent, err := NewAgent(AgentConfig{
		CameraID: "mock-camera", Token: "local-test-token", SignalingURL: "ws://127.0.0.1:1/session",
		Environment: "development", AllowInsecureDevelopment: true, VideoSource: "mock-sdk", VideoCodec: "h264",
		MockSDKFault: string(mockFaultInitialize),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.Run(context.Background()); err == nil || err.Error() != "mock SDK initialization failed" {
		t.Fatalf("initialization error=%v", err)
	}
	if agent.deviceSDK.Status().Initialized {
		t.Fatal("failed SDK was reported initialized")
	}
}

func TestMockSDKAgentOwnsOneDeviceLifetimeAcrossRunAndCancellation(t *testing.T) {
	agent, err := NewAgent(AgentConfig{
		CameraID: "mock-camera", Token: "local-test-token", SignalingURL: "ws://127.0.0.1:1/session",
		Environment: "development", AllowInsecureDevelopment: true, ReconnectInterval: time.Millisecond,
		VideoSource: "mock-sdk", VideoCodec: "h264", MockSDKProfile: "leekgovision-lkg-ipgc4653-reference",
	})
	if err != nil {
		t.Fatal(err)
	}
	sdk := agent.deviceSDK.(*mockCameraSDK)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- agent.Run(ctx) }()
	select {
	case <-sdk.initializedCh:
	case <-time.After(time.Second):
		cancel()
		<-done
		t.Fatal("agent did not initialize mock SDK")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("agent cancellation error=%v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("agent did not stop promptly after root cancellation")
	}
	if sdk.initN != 1 || !sdk.Status().Shutdown || sdk.Status().EncoderActive {
		t.Fatalf("agent SDK lifecycle init=%d status=%+v", sdk.initN, sdk.Status())
	}
}

func TestMockSDKEncoderStartupStallHonorsCancellation(t *testing.T) {
	sdk, err := newMockCameraSDK("generic-linux", string(mockFaultEncoderStartupStall), func() encodedVideoSource { return newMockH264Source() })
	if err != nil {
		t.Fatal(err)
	}
	if err := sdk.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	source := newMockSDKVideoSource(sdk, sdk.VideoFormat(640, 360, 15))
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	started := time.Now()
	err = source.Open(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("startup stall error=%v", err)
	}
	if time.Since(started) > time.Second {
		t.Fatal("startup stall did not cancel promptly")
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMockSDKReadCancellationClosesEncoderPromptly(t *testing.T) {
	mediaSource := &blockingMockReadSource{started: make(chan struct{}), closed: make(chan struct{})}
	sdk, err := newMockCameraSDK("generic-linux", "", func() encodedVideoSource { return mediaSource })
	if err != nil {
		t.Fatal(err)
	}
	if err := sdk.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runVideoSourceWithAudio(ctx, func() encodedVideoSource {
			return newMockSDKVideoSource(sdk, sdk.VideoFormat(640, 360, 15))
		}, testVideoTrack(t), nil, nil, func(error) {})
	}()
	select {
	case <-mediaSource.started:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("mock SDK read did not block")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("canceled source returned error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("mock SDK cancellation did not stop the encoder promptly")
	}
	if sdk.Status().EncoderActive {
		t.Fatalf("encoder remained active after cancellation: %+v", sdk.Status())
	}
	select {
	case <-mediaSource.closed:
	default:
		t.Fatal("underlying SDK media source was not closed")
	}
}

func TestMockSDKBufferOwnershipAndExactlyOnceRelease(t *testing.T) {
	var releases atomic.Int32
	sdk, err := newMockCameraSDK("generic-linux", "", func() encodedVideoSource {
		return newMockH264Source(mockAccessUnit(0, true, &releases), mockAccessUnit(1, false, &releases))
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := sdk.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	encoder, err := sdk.StartEncoder(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	unit, err := encoder.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := encoder.Read(context.Background()); err == nil {
		t.Fatal("SDK reused/read another buffer before release")
	}
	unit.Release()
	unit.Release()
	if releases.Load() != 1 || unit.Data != nil {
		t.Fatalf("release count=%d data=%v", releases.Load(), unit.Data)
	}
	next, err := encoder.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	next.Release()
	if releases.Load() != 2 {
		t.Fatalf("second buffer release count=%d", releases.Load())
	}
	_ = encoder.Stop()
}

func TestMockSDKFaultsPreserveKeyframeGateAndTimestampDiscontinuity(t *testing.T) {
	t.Run("missing initial keyframe recovers at next IDR", func(t *testing.T) {
		var releases atomic.Int32
		sdk, err := newMockCameraSDK("generic-linux", string(mockFaultMissingKeyframes), func() encodedVideoSource {
			return newMockH264Source(mockAccessUnit(0, true, &releases), mockAccessUnit(1, false, &releases), mockAccessUnit(2, true, &releases))
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := sdk.Initialize(context.Background()); err != nil {
			t.Fatal(err)
		}
		source := newMockSDKVideoSource(sdk, sdk.VideoFormat(640, 360, 15))
		if err := source.Open(context.Background()); err != nil {
			t.Fatal(err)
		}
		var written atomic.Int32
		var readyErr error
		err = consumeEncodedVideo(context.Background(), source, source.Format(), func(media.Sample) error {
			written.Add(1)
			return nil
		}, func(err error) { readyErr = err })
		if err == nil || readyErr != nil || written.Load() != 1 || releases.Load() != 3 {
			t.Fatalf("missing keyframe result err=%v writes=%d releases=%d", err, written.Load(), releases.Load())
		}
		_ = source.Close()
	})

	t.Run("timestamp reset", func(t *testing.T) {
		var releases atomic.Int32
		sdk, err := newMockCameraSDK("generic-linux", string(mockFaultTimestampJump), func() encodedVideoSource {
			return newMockH264Source(mockAccessUnit(0, true, &releases), mockAccessUnit(1, false, &releases), mockAccessUnit(2, true, &releases))
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := sdk.Initialize(context.Background()); err != nil {
			t.Fatal(err)
		}
		source := newMockSDKVideoSource(sdk, sdk.VideoFormat(640, 360, 15))
		if err := source.Open(context.Background()); err != nil {
			t.Fatal(err)
		}
		var durations []time.Duration
		err = consumeEncodedVideo(context.Background(), source, source.Format(), func(sample media.Sample) error {
			durations = append(durations, sample.Duration)
			return nil
		}, func(error) {})
		if err == nil || len(durations) != 3 {
			t.Fatalf("timestamp restart result err=%v durations=%v", err, durations)
		}
		want := time.Duration(66_666_667)
		if durations[0] != want || durations[1] != want || durations[2] != want || releases.Load() != 3 {
			t.Fatalf("timestamp reset durations=%v releases=%d", durations, releases.Load())
		}
		_ = source.Close()
	})
}

func TestMockSDKAgentConfigKeepsVP8DefaultAndH264DevelopmentOnly(t *testing.T) {
	base := AgentConfig{CameraID: "camera", Token: "token", SignalingURL: "ws://localhost/session", Environment: "development", AllowInsecureDevelopment: true}
	defaultAgent, err := NewAgent(base)
	if err != nil || defaultAgent.videoFormat.Codec != videoCodecVP8 {
		t.Fatalf("default source codec=%v err=%v", defaultAgent, err)
	}
	mock := base
	mock.VideoSource = "mock-sdk"
	mock.VideoCodec = "h264"
	if _, err = NewAgent(mock); err != nil {
		t.Fatal("default generic mock profile rejected:", err)
	}
	mock.MockSDKProfile = "leekgovision-lkg-ipgc4653-reference"
	if _, err = NewAgent(mock); err != nil {
		t.Fatal("reference mock profile rejected:", err)
	}
	mock.Environment = "production"
	mock.SignalingURL = "wss://camera.example/session"
	mock.AllowInsecureDevelopment = false
	if _, err = NewAgent(mock); err == nil {
		t.Fatal("mock H.264 unexpectedly accepted outside development")
	}
}
