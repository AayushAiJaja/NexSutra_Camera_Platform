package virtualcameralab

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeProcess struct {
	once      sync.Once
	done      chan struct{}
	mu        sync.Mutex
	err       error
	stopCalls atomic.Int32
}

func newFakeProcess() *fakeProcess           { return &fakeProcess{done: make(chan struct{})} }
func (p *fakeProcess) Done() <-chan struct{} { return p.done }
func (p *fakeProcess) Err() error            { p.mu.Lock(); defer p.mu.Unlock(); return p.err }
func (p *fakeProcess) Stop()                 { p.stopCalls.Add(1); p.exit(nil) }
func (p *fakeProcess) exit(err error) {
	p.once.Do(func() { p.mu.Lock(); p.err = err; p.mu.Unlock(); close(p.done) })
}

type processSet struct {
	mu    sync.Mutex
	items map[string]*fakeProcess
}

func (p *processSet) get(id string) *fakeProcess {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.items[id]
}

func managerFixture(t *testing.T, ready readinessCheck) (*Manager, *processSet) {
	t.Helper()
	root := t.TempDir()
	cameras := []CameraConfig{}
	for i := 1; i <= 3; i++ {
		name := string(rune('0'+i)) + " source video.mov"
		if err := os.WriteFile(filepath.Join(root, name), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		cameras = append(cameras, CameraConfig{ID: "TM-CAM-000" + string(rune('0'+4+i)), DisplayName: "Virtual " + string(rune('0'+i)), Manufacturer: "Lab", Model: "Wi-Fi Camera", ProfileID: "camprof_test_00" + string(rune('0'+i)), ProfileName: "main", VideoFile: name, RTSPPath: "path-00" + string(rune('0'+i)), Width: 640, Height: 360, FPS: 15})
	}
	processes := &processSet{items: map[string]*fakeProcess{}}
	factory := func(_ context.Context, c CameraConfig, _, _ string) (Process, error) {
		p := newFakeProcess()
		processes.mu.Lock()
		processes.items[c.ID] = p
		processes.mu.Unlock()
		return p, nil
	}
	if ready == nil {
		ready = func(context.Context, string) (bool, error) { return true, nil }
	}
	pathCamera := map[string]string{}
	for _, camera := range cameras {
		pathCamera[camera.RTSPPath] = camera.ID
	}
	configuredReady := ready
	ready = func(ctx context.Context, path string) (bool, error) {
		process := processes.get(pathCamera[path])
		if process == nil {
			return false, nil
		}
		select {
		case <-process.Done():
			return false, nil
		default:
		}
		return configuredReady(ctx, path)
	}
	cfg := Config{Cameras: cameras, MediaRoot: root, RTSPBaseURL: "rtsp://mediamtx:8554", MediaMTXAPI: "http://mediamtx:9997", Environment: "development"}
	m, err := newManager(cfg, factory, ready)
	if err != nil {
		t.Fatal(err)
	}
	m.allowPublisher = true
	m.startupTimeout = 500 * time.Millisecond
	m.removeTimeout = 25 * time.Millisecond
	return m, processes
}

func TestIndependentCameraStreamsAndFailureIsolation(t *testing.T) {
	manager, processes := managerFixture(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	first, err := manager.Start(ctx, "TM-CAM-0005")
	if err != nil || first.StreamState != "STREAMING" {
		t.Fatalf("first start: %+v %v", first, err)
	}
	second, err := manager.Start(ctx, "TM-CAM-0006")
	if err != nil || second.StreamState != "STREAMING" {
		t.Fatalf("second start: %+v %v", second, err)
	}
	if _, err = manager.SetFault("TM-CAM-0006", "online"); err != nil {
		t.Fatal(err)
	}
	stillStreaming, _ := manager.Status("TM-CAM-0006")
	select {
	case <-processes.get("TM-CAM-0006").Done():
		t.Fatal("idempotent online hook stopped the publisher")
	default:
	}
	if stillStreaming.StreamState != "STREAMING" {
		t.Fatalf("idempotent online hook changed an active stream: %+v", stillStreaming)
	}
	processes.get("TM-CAM-0005").exit(context.DeadlineExceeded)
	time.Sleep(10 * time.Millisecond)
	failed, _ := manager.Status("TM-CAM-0005")
	healthy, _ := manager.Status("TM-CAM-0006")
	if failed.StreamState != "FAILED" || healthy.StreamState != "STREAMING" {
		t.Fatalf("camera failure leaked: failed=%+v healthy=%+v", failed, healthy)
	}
	if _, err = manager.Stop("TM-CAM-0005"); err != nil {
		t.Fatal(err)
	}
	if _, err = manager.Stop("TM-CAM-0005"); err != nil {
		t.Fatal(err)
	}
	if _, err = manager.Start(ctx, "TM-CAM-0005"); err != nil {
		t.Fatalf("recovery start failed: %v", err)
	}
	if _, err = manager.SetFault("TM-CAM-0006", "offline"); err != nil {
		t.Fatal(err)
	}
	offline, _ := manager.Status("TM-CAM-0006")
	stillHealthy, _ := manager.Status("TM-CAM-0005")
	if offline.State != "offline" || stillHealthy.StreamState != "STREAMING" {
		t.Fatalf("offline state affected another camera: %+v %+v", offline, stillHealthy)
	}
	if _, err = manager.SetFault("TM-CAM-0006", "online"); err != nil {
		t.Fatal(err)
	}
	if _, err = manager.Start(ctx, "TM-CAM-0006"); err != nil {
		t.Fatalf("online recovery failed: %v", err)
	}
	if _, err = manager.Start(ctx, "TM-CAM-0007"); err != nil {
		t.Fatalf("third independent camera failed: %v", err)
	}
	if _, err = manager.SetFault("TM-CAM-0007", "interrupt"); err != nil {
		t.Fatal(err)
	}
	interrupted, _ := manager.Status("TM-CAM-0007")
	if interrupted.StreamState != "FAILED" || interrupted.State != "online" {
		t.Fatalf("stream interruption conflated camera connection state: %+v", interrupted)
	}
	if _, err = manager.SetFault("TM-CAM-0007", "recover"); err != nil {
		t.Fatal(err)
	}
	if _, err = manager.Start(ctx, "TM-CAM-0007"); err != nil {
		t.Fatalf("interrupted camera did not recover: %v", err)
	}
}

func TestRTSPPublisherIsDisabledBeforeReadinessOrProcessCreation(t *testing.T) {
	manager, processes := managerFixture(t, func(context.Context, string) (bool, error) {
		t.Fatal("readiness must not be checked while publishing is contained")
		return false, nil
	})
	manager.allowPublisher = false
	manager.config.RTSPBaseURL = "rtsp://synthetic-user:synthetic-password@mediamtx:8554"

	runtime, err := manager.Start(context.Background(), "TM-CAM-0005")
	if !errors.Is(err, ErrRTSPPublishingDisabled) {
		t.Fatalf("Start error = %v, want ErrRTSPPublishingDisabled", err)
	}
	if runtime.CameraID != "" {
		t.Fatalf("disabled Start returned runtime: %+v", runtime)
	}
	if process := processes.get("TM-CAM-0005"); process != nil {
		t.Fatal("disabled Start created a publisher process")
	}
	status, err := manager.Status("TM-CAM-0005")
	if err != nil || status.StreamState != "STOPPED" {
		t.Fatalf("disabled Start changed state: status=%+v err=%v", status, err)
	}
}

func TestFFmpegFactoryIsDisabledBeforeLaunchingChildren(t *testing.T) {
	process, err := launchFFmpeg(context.Background(), CameraConfig{}, "synthetic-media.mp4", "rtsp://sentinel:sentinel@mediamtx:8554/cam001")
	if process != nil {
		t.Fatal("disabled FFmpeg factory returned a process")
	}
	if !errors.Is(err, ErrRTSPPublishingDisabled) {
		t.Fatalf("launchFFmpeg error = %v, want ErrRTSPPublishingDisabled", err)
	}
}

func TestConcurrentRepeatedStartStopIsIdempotent(t *testing.T) {
	manager, _ := managerFixture(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				_, _ = manager.Start(ctx, "TM-CAM-0005")
			} else {
				_, _ = manager.Stop("TM-CAM-0005")
			}
		}(i)
	}
	wg.Wait()
	if _, err := manager.Stop("TM-CAM-0005"); err != nil {
		t.Fatal(err)
	}
	state, _ := manager.Status("TM-CAM-0005")
	if state.Streaming || state.StreamState != "STOPPED" {
		t.Fatalf("unexpected final state: %+v", state)
	}
}

func TestFFmpegArgumentsRouteEachCameraAndMapOnlyMediaTracks(t *testing.T) {
	camera := CameraConfig{Width: 640, Height: 360, FPS: 15}
	args := ffmpegArgs(camera, "/sim_videos/one clip.mov", "rtsp://mediamtx:8554/path-one", true)
	joined := strings.Join(args, " ")
	for _, expected := range []string{"-stream_loop -1", "-map 0:v:0", "-map 0:a:0", "-c:v libx264", "-c:a pcm_mulaw", "-ar 8000", "-ac 1", "fps=15", "pad=640:360", "rtsp://mediamtx:8554/path-one"} {
		if !strings.Contains(joined, expected) {
			t.Errorf("FFmpeg args missing %q: %s", expected, joined)
		}
	}
	if strings.Contains(joined, "0:d:") || strings.Contains(joined, "0:s:") {
		t.Fatalf("auxiliary data/subtitle streams were mapped: %s", joined)
	}
	silent := strings.Join(ffmpegArgs(camera, "/sim_videos/silent.mov", "rtsp://mediamtx:8554/path-two", false), " ")
	if !strings.Contains(silent, "anullsrc=channel_layout=mono:sample_rate=8000") || !strings.Contains(silent, "-map 1:a:0") || strings.Contains(silent, "-map 0:a:0") {
		t.Fatalf("video-only source did not get one silent audio track: %s", silent)
	}
	if strings.Contains(silent, "path-one") {
		t.Fatal("camera media routing leaked between sources")
	}
}

func TestMediaStreamTypesIdentifiesVideoAndOptionalAudio(t *testing.T) {
	video, audio := mediaStreamTypes("video\naudio\nsubtitle\n")
	if !video || !audio {
		t.Fatalf("expected video and audio tracks, got video=%t audio=%t", video, audio)
	}
	video, audio = mediaStreamTypes("video\n")
	if !video || audio {
		t.Fatalf("video-only source classified incorrectly: video=%t audio=%t", video, audio)
	}
	video, audio = mediaStreamTypes("audio\n")
	if video || !audio {
		t.Fatalf("audio-only source classified incorrectly: video=%t audio=%t", video, audio)
	}
}

func TestReadinessFailureAndOfflineRejectStart(t *testing.T) {
	manager, _ := managerFixture(t, func(context.Context, string) (bool, error) { return false, nil })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := manager.Start(ctx, "TM-CAM-0005"); err == nil {
		t.Fatal("expected bounded readiness failure")
	}
	state, _ := manager.Status("TM-CAM-0005")
	if state.StreamState != "FAILED" {
		t.Fatalf("startup failure not visible: %+v", state)
	}
	if _, err := manager.SetFault("TM-CAM-0005", "offline"); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Start(ctx, "TM-CAM-0005"); err == nil {
		t.Fatal("offline camera should not start")
	}
}

func TestStopDuringStartupCancelsFactoryAndLeavesNoStartingState(t *testing.T) {
	manager, _ := managerFixture(t, func(context.Context, string) (bool, error) { return false, nil })
	started := make(chan error, 1)
	go func() { _, err := manager.Start(context.Background(), "TM-CAM-0005"); started <- err }()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		status, _ := manager.Status("TM-CAM-0005")
		if status.StreamState == "STARTING" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	stopped, err := manager.Stop("TM-CAM-0005")
	if err != nil || stopped.StreamState != "STOPPED" {
		t.Fatalf("stop during startup: %+v %v", stopped, err)
	}
	select {
	case startErr := <-started:
		if startErr == nil || !strings.Contains(startErr.Error(), "cancelled") || strings.Contains(startErr.Error(), "publisher exited") {
			t.Fatalf("user stop did not preserve cancellation semantics: %v", startErr)
		}
	case <-time.After(time.Second):
		t.Fatal("startup did not exit after stop")
	}
	status, _ := manager.Status("TM-CAM-0005")
	if status.StreamState != "STOPPED" || status.Streaming {
		t.Fatalf("stale startup state remained: %+v", status)
	}
}

func TestPublisherExitBeforeReadyIncludesExitStatusAndRuntimeFailure(t *testing.T) {
	manager, _ := managerFixture(t, func(context.Context, string) (bool, error) { return false, nil })
	process := newFakeProcess()
	var readinessChecks atomic.Int32
	originalReady := manager.ready
	manager.ready = func(ctx context.Context, path string) (bool, error) {
		readinessChecks.Add(1)
		return originalReady(ctx, path)
	}
	manager.factory = func(context.Context, CameraConfig, string, string) (Process, error) {
		process.exit(errors.New("exit status 23: codec failure"))
		return process, nil
	}
	_, err := manager.Start(context.Background(), "TM-CAM-0005")
	if err == nil || !strings.Contains(err.Error(), "status 23") || !strings.Contains(err.Error(), "codec failure") {
		t.Fatalf("publisher exit diagnostics missing: %v", err)
	}
	state, _ := manager.Status("TM-CAM-0005")
	if state.StreamState != "FAILED" || state.Streaming || !strings.Contains(state.StreamError, "status 23") {
		t.Fatalf("publisher exit reported inconsistent state: %+v", state)
	}
	if state.StreamError != err.Error() {
		t.Fatalf("returned error %q disagrees with runtime failure %q", err, state.StreamError)
	}
	if process.stopCalls.Load() != 0 {
		t.Fatalf("already-exited publisher was stopped %d times", process.stopCalls.Load())
	}
	select {
	case <-process.Done():
	default:
		t.Fatal("failed publisher remained alive")
	}
	if readinessChecks.Load() < 2 {
		t.Fatalf("publisher path cleanup was not checked after preflight: %d readiness checks", readinessChecks.Load())
	}
}

func TestPublisherExitAndStartupCancellationBothReadyPrefersExitDiagnostic(t *testing.T) {
	manager, _ := managerFixture(t, func(context.Context, string) (bool, error) { return false, nil })
	process := newFakeProcess()
	manager.factory = func(context.Context, CameraConfig, string, string) (Process, error) {
		return process, nil
	}
	readinessEntered := make(chan struct{})
	bothReady := make(chan struct{})
	var readinessCalls atomic.Int32
	manager.ready = func(ctx context.Context, _ string) (bool, error) {
		call := readinessCalls.Add(1)
		if call == 2 {
			close(readinessEntered)
			<-ctx.Done()
			select {
			case <-process.Done():
				close(bothReady)
			default:
				return false, errors.New("startup canceled before publisher termination became observable")
			}
			return false, ctx.Err()
		}
		return false, nil
	}
	startResult := make(chan error, 1)
	go func() {
		_, err := manager.Start(context.Background(), "TM-CAM-0005")
		startResult <- err
	}()
	select {
	case <-readinessEntered:
	case <-time.After(time.Second):
		t.Fatal("startup did not enter the synchronized readiness check")
	}
	process.exit(errors.New("exit status 23: codec failure"))
	select {
	case <-bothReady:
	case <-time.After(time.Second):
		t.Fatal("publisher exit and startup cancellation were not simultaneously observable")
	}
	var err error
	select {
	case err = <-startResult:
	case <-time.After(time.Second):
		t.Fatal("startup did not return after publisher exit")
	}
	if err == nil || !strings.Contains(err.Error(), "status 23") || !strings.Contains(err.Error(), "codec failure") {
		t.Fatalf("simultaneously observable publisher exit lost diagnostics: %v", err)
	}
	state, _ := manager.Status("TM-CAM-0005")
	if state.StreamState != "FAILED" || state.Streaming || state.StreamError != err.Error() {
		t.Fatalf("returned error and runtime failure disagree: err=%v state=%+v", err, state)
	}
	if process.stopCalls.Load() != 0 {
		t.Fatalf("already-exited publisher was stopped %d times", process.stopCalls.Load())
	}
}

type controlledStopProcess struct {
	once      sync.Once
	done      chan struct{}
	stopCalls atomic.Int32
	stopSeen  chan struct{}
	mu        sync.Mutex
	err       error
}

func newControlledStopProcess() *controlledStopProcess {
	return &controlledStopProcess{done: make(chan struct{}), stopSeen: make(chan struct{})}
}

func (p *controlledStopProcess) Done() <-chan struct{} { return p.done }
func (p *controlledStopProcess) Err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}
func (p *controlledStopProcess) Stop() {
	p.stopCalls.Add(1)
	select {
	case <-p.stopSeen:
	default:
		close(p.stopSeen)
	}
}
func (p *controlledStopProcess) exit(err error) {
	p.once.Do(func() {
		p.mu.Lock()
		p.err = err
		p.mu.Unlock()
		close(p.done)
	})
}

func TestConcurrentStopAndPublisherExitPreservesIntentionalCancellation(t *testing.T) {
	manager, _ := managerFixture(t, func(context.Context, string) (bool, error) { return false, nil })
	process := newControlledStopProcess()
	factoryReturned := make(chan struct{})
	manager.factory = func(context.Context, CameraConfig, string, string) (Process, error) {
		close(factoryReturned)
		return process, nil
	}
	startResult := make(chan error, 1)
	go func() {
		_, err := manager.Start(context.Background(), "TM-CAM-0005")
		startResult <- err
	}()
	select {
	case <-factoryReturned:
	case <-time.After(time.Second):
		t.Fatal("publisher factory did not run")
	}

	stopResult := make(chan error, 1)
	go func() {
		_, err := manager.Stop("TM-CAM-0005")
		stopResult <- err
	}()
	select {
	case <-process.stopSeen:
	case <-time.After(time.Second):
		t.Fatal("stop did not reach the publisher")
	}
	state, _ := manager.Status("TM-CAM-0005")
	if state.StreamState != "STOPPING" {
		t.Fatalf("publisher termination was triggered before stop owned lifecycle: %+v", state)
	}
	process.exit(errors.New("exit status 23: codec failure"))

	select {
	case err := <-startResult:
		if err == nil || !strings.Contains(err.Error(), "cancelled") {
			t.Fatalf("concurrent user stop did not return cancellation: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("startup did not return after concurrent stop and exit")
	}
	select {
	case err := <-stopResult:
		if err != nil {
			t.Fatalf("stop cleanup failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stop did not finish cleanup")
	}
	if process.stopCalls.Load() != 1 {
		t.Fatalf("publisher Stop called %d times, want exactly one", process.stopCalls.Load())
	}
	select {
	case <-process.Done():
	default:
		t.Fatal("publisher remained orphaned after stop")
	}
	state, _ = manager.Status("TM-CAM-0005")
	if state.StreamState != "STOPPED" || state.Streaming {
		t.Fatalf("intentional stop left failure or streaming state: %+v", state)
	}
}

func TestPublisherAliveUntilReadinessDeadlineIsReportedAndCleaned(t *testing.T) {
	manager, processes := managerFixture(t, func(context.Context, string) (bool, error) { return false, nil })
	manager.startupTimeout = 80 * time.Millisecond
	started := time.Now()
	_, err := manager.Start(context.Background(), "TM-CAM-0005")
	if err == nil || !strings.Contains(err.Error(), "did not become ready") {
		t.Fatalf("expected a readiness timeout, got %v", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("bounded startup took too long: %s", elapsed)
	}
	process := processes.get("TM-CAM-0005")
	if process == nil {
		t.Fatal("publisher process was not created")
	}
	select {
	case <-process.Done():
	default:
		t.Fatal("publisher process was not cleaned up after readiness timeout")
	}
	state, _ := manager.Status("TM-CAM-0005")
	if state.StreamState != "FAILED" || state.Streaming {
		t.Fatalf("readiness timeout reported inconsistent state: %+v", state)
	}
}

func TestPublisherReadyWithinExistingDeadline(t *testing.T) {
	manager, _ := managerFixture(t, func(context.Context, string) (bool, error) { return true, nil })
	manager.startupTimeout = 12 * time.Second
	started := time.Now()
	state, err := manager.Start(context.Background(), "TM-CAM-0005")
	if err != nil || state.StreamState != "STREAMING" {
		t.Fatalf("publisher failed to become ready: %+v %v", state, err)
	}
	if elapsed := time.Since(started); elapsed >= manager.startupTimeout {
		t.Fatalf("publisher became ready after deadline: %s", elapsed)
	}
}

func TestFailedStartupCanBeExplicitlyRestarted(t *testing.T) {
	var ready atomic.Bool
	manager, _ := managerFixture(t, func(context.Context, string) (bool, error) { return ready.Load(), nil })
	manager.startupTimeout = 300 * time.Millisecond
	if _, err := manager.Start(context.Background(), "TM-CAM-0005"); err == nil {
		t.Fatal("initial unavailable publisher unexpectedly started")
	}
	ready.Store(true)
	state, err := manager.Start(context.Background(), "TM-CAM-0005")
	if err != nil || state.StreamState != "STREAMING" {
		t.Fatalf("explicit restart failed: %+v %v", state, err)
	}
}

func TestCallerTimeoutCleansPublisherBeforeReturningAndAllowsRestart(t *testing.T) {
	var ready atomic.Bool
	manager, processes := managerFixture(t, func(context.Context, string) (bool, error) { return ready.Load(), nil })
	manager.startupTimeout = time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	_, err := manager.Start(ctx, "TM-CAM-0005")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("caller timeout cause was not preserved: %v", err)
	}
	process := processes.get("TM-CAM-0005")
	if process == nil {
		t.Fatal("timed-out startup did not create a publisher")
	}
	select {
	case <-process.Done():
	default:
		t.Fatal("publisher remained active after caller timeout")
	}
	state, _ := manager.Status("TM-CAM-0005")
	if state.StreamState != "FAILED" || state.Streaming {
		t.Fatalf("timed-out startup left misleading runtime state: %+v", state)
	}
	ready.Store(true)
	state, err = manager.Start(context.Background(), "TM-CAM-0005")
	if err != nil || state.StreamState != "STREAMING" {
		t.Fatalf("explicit start after caller timeout failed: %+v %v", state, err)
	}
}

func TestCallerCancellationAtReadinessCleansPublisher(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var cancelOnce sync.Once
	manager, processes := managerFixture(t, func(context.Context, string) (bool, error) {
		cancelOnce.Do(cancel)
		return true, nil
	})
	_, err := manager.Start(ctx, "TM-CAM-0005")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("readiness race did not preserve caller cancellation: %v", err)
	}
	process := processes.get("TM-CAM-0005")
	if process == nil {
		t.Fatal("readiness race did not create a publisher")
	}
	select {
	case <-process.Done():
	default:
		t.Fatal("publisher remained active after readiness/cancellation race")
	}
	state, _ := manager.Status("TM-CAM-0005")
	if state.StreamState != "FAILED" || state.Streaming {
		t.Fatalf("readiness/cancellation race left misleading state: %+v", state)
	}
}

func TestRepeatedStopRestartLifecycle(t *testing.T) {
	manager, _ := managerFixture(t, nil)
	for cycle := 0; cycle < 5; cycle++ {
		state, err := manager.Start(context.Background(), "TM-CAM-0005")
		if err != nil || state.StreamState != "STREAMING" {
			t.Fatalf("cycle %d start: %+v %v", cycle+1, state, err)
		}
		state, err = manager.Stop("TM-CAM-0005")
		if err != nil || state.StreamState != "STOPPED" || state.Streaming {
			t.Fatalf("cycle %d stop: %+v %v", cycle+1, state, err)
		}
	}
}

func TestConcurrentStartsCreateOnePublisher(t *testing.T) {
	manager, _ := managerFixture(t, nil)
	var starts atomic.Int32
	original := manager.factory
	manager.factory = func(ctx context.Context, camera CameraConfig, file, target string) (Process, error) {
		starts.Add(1)
		return original(ctx, camera, file, target)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < cap(errs); i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := manager.Start(context.Background(), "TM-CAM-0005"); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent start failed: %v", err)
		}
	}
	if got := starts.Load(); got != 1 {
		t.Fatalf("created %d publisher processes, want one", got)
	}
}

func TestCleanupFailureIsReportedAndBlocksDuplicateStart(t *testing.T) {
	manager, _ := managerFixture(t, func(context.Context, string) (bool, error) { return false, nil })
	manager.startupTimeout = 30 * time.Millisecond
	manager.removeTimeout = 20 * time.Millisecond
	stuck := &stuckProcess{done: make(chan struct{})}
	var starts atomic.Int32
	manager.factory = func(context.Context, CameraConfig, string, string) (Process, error) {
		starts.Add(1)
		return stuck, nil
	}
	_, err := manager.Start(context.Background(), "TM-CAM-0005")
	if err == nil || !strings.Contains(err.Error(), "publisher process did not exit") {
		t.Fatalf("cleanup failure not reported: %v", err)
	}
	state, _ := manager.Status("TM-CAM-0005")
	if state.StreamState != "FAILED" || !strings.Contains(state.StreamError, "cleanup") {
		t.Fatalf("cleanup failure missing from runtime: %+v", state)
	}
	if _, err := manager.Start(context.Background(), "TM-CAM-0005"); err == nil {
		t.Fatal("restart started while the previous publisher was still active")
	}
	if got := starts.Load(); got != 1 {
		t.Fatalf("duplicate publisher factory calls: %d", got)
	}
}

type stuckProcess struct{ done chan struct{} }

func (p *stuckProcess) Done() <-chan struct{} { return p.done }
func (p *stuckProcess) Err() error            { return nil }
func (p *stuckProcess) Stop()                 {}

func TestBoundedDiagnosticCaptureAndSanitization(t *testing.T) {
	buffer := &boundedBuffer{limit: 32}
	_, _ = buffer.Write([]byte("0123456789"))
	_, _ = buffer.Write([]byte("abcdefghijklmnopqrstuvwxyz"))
	if got := buffer.String(); got != "456789abcdefghijklmnopqrstuvwxyz" {
		t.Fatalf("bounded stderr tail = %q", got)
	}
	if len(buffer.String()) > buffer.limit {
		t.Fatalf("stderr exceeded configured limit: %d", len(buffer.String()))
	}
	diagnostic := sanitizeDiagnostic(`Authorization: Bearer abc.def token=secret /tmp/private/video.mov connection to rtsp://user:pass@mediamtx:8554/live?signature=abc`)
	for _, secret := range []string{"abc.def", "secret", "private/video.mov", "user:pass", "signature=abc"} {
		if strings.Contains(diagnostic, secret) {
			t.Errorf("diagnostic leaked %q: %s", secret, diagnostic)
		}
	}
	if !strings.Contains(diagnostic, "mediamtx:8554") {
		t.Errorf("sanitization removed useful publisher host context: %s", diagnostic)
	}
}

func TestUnexpectedPublisherExitClearsStreamingRuntime(t *testing.T) {
	manager, processes := managerFixture(t, nil)
	if _, err := manager.Start(context.Background(), "TM-CAM-0005"); err != nil {
		t.Fatal(err)
	}
	process := processes.get("TM-CAM-0005")
	process.exit(fmt.Errorf("exit status 17: invalid codec"))
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		state, _ := manager.Status("TM-CAM-0005")
		if state.StreamState == "FAILED" {
			if state.Streaming || !strings.Contains(state.StreamError, "status 17") {
				t.Fatalf("unexpected process state/error: %+v", state)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("runtime remained healthy after publisher exit")
}

func TestStaleReadyPathCannotBeAdopted(t *testing.T) {
	manager, _ := managerFixture(t, func(context.Context, string) (bool, error) { return true, nil })
	// The fixture's initial false result represents an absent path; make the path
	// appear stale before the manager begins a new generation.
	manager.ready = func(context.Context, string) (bool, error) { return true, nil }
	if _, err := manager.Start(context.Background(), "TM-CAM-0005"); err == nil || !strings.Contains(err.Error(), "already published") {
		t.Fatalf("stale MediaMTX path was adopted: %v", err)
	}
}
