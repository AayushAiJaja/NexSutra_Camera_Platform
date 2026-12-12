package virtualcameralab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"isp_management_abstraction/internal/camera/ffmpegcmd"
)

const ffmpegDiagnosticLimit = 8 * 1024

type Runtime struct {
	CameraID    string    `json:"camera_id"`
	State       string    `json:"state"`
	Streaming   bool      `json:"streaming"`
	StreamState string    `json:"stream_state"`
	StreamError string    `json:"stream_error,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Process interface {
	Done() <-chan struct{}
	Err() error
	Stop()
}

type processFactory func(context.Context, CameraConfig, string, string) (Process, error)
type readinessCheck func(context.Context, string) (bool, error)

type cameraState struct {
	cfg        CameraConfig
	mu         sync.Mutex
	online     bool
	runtime    Runtime
	generation uint64
	ctx        context.Context
	cancel     context.CancelFunc
	process    Process
	startDone  chan struct{}
	stopDone   chan struct{}
}

type Manager struct {
	config         Config
	cameras        map[string]*cameraState
	factory        processFactory
	ready          readinessCheck
	startupTimeout time.Duration
	removeTimeout  time.Duration
}

func NewManager(cfg Config) (*Manager, error) {
	return newManager(cfg, launchFFmpeg, newMediaMTXReadiness(cfg.MediaMTXAPI, cfg.MediaMTXAPIUsername, cfg.MediaMTXAPIPassword))
}

func newManager(cfg Config, factory processFactory, ready readinessCheck) (*Manager, error) {
	if len(cfg.Cameras) < 3 || cfg.MediaRoot == "" || factory == nil || ready == nil {
		return nil, errors.New("at least three cameras, a media root, and process/readiness handlers are required")
	}
	m := &Manager{config: cfg, cameras: make(map[string]*cameraState, len(cfg.Cameras)), factory: factory, ready: ready, startupTimeout: 12 * time.Second, removeTimeout: 3 * time.Second}
	for _, camera := range cfg.Cameras {
		if _, exists := m.cameras[camera.ID]; exists {
			return nil, errors.New("duplicate camera ID")
		}
		m.cameras[camera.ID] = &cameraState{cfg: camera, online: true, runtime: Runtime{CameraID: camera.ID, State: "online", StreamState: "STOPPED", UpdatedAt: time.Now().UTC()}}
	}
	return m, nil
}

func (m *Manager) Configured() []CameraConfig {
	result := make([]CameraConfig, 0, len(m.cameras))
	for _, c := range m.config.Cameras {
		result = append(result, c)
	}
	return result
}

func (m *Manager) Status(id string) (Runtime, error) {
	c, ok := m.cameras[id]
	if !ok {
		return Runtime{}, ErrNotFound
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	result := c.runtime
	if !c.online {
		result.State = "offline"
	}
	return result, nil
}

func (m *Manager) Start(ctx context.Context, id string) (Runtime, error) {
	if err := ctx.Err(); err != nil {
		return Runtime{}, err
	}
	c, ok := m.cameras[id]
	if !ok {
		return Runtime{}, ErrNotFound
	}
	// Validate the file at the point of use as local assets can be removed after startup.
	file, err := m.mediaFile(c.cfg)
	if err != nil {
		return Runtime{}, err
	}
	c.mu.Lock()
	if !c.online {
		c.mu.Unlock()
		return Runtime{}, errors.New("camera is offline")
	}
	if c.runtime.StreamState == "STREAMING" {
		result := c.runtime
		process, processCtx := c.process, c.ctx
		generation := c.generation
		c.mu.Unlock()
		if process == nil || processCtx == nil || processCtx.Err() != nil {
			reason := "publisher process is not active"
			m.fail(c, generation, reason)
			return Runtime{}, errors.New(reason)
		}
		select {
		case <-process.Done():
			failure := processFailureError("media producer exited unexpectedly", process.Err())
			reason := failure.Error()
			m.fail(c, generation, reason)
			state, _ := m.Status(id)
			return state, failure
		default:
		}
		ready, readyErr := m.ready(processCtx, c.cfg.RTSPPath)
		if readyErr != nil || !ready {
			reason := "MediaMTX publisher is no longer ready"
			if readyErr != nil {
				reason = "MediaMTX readiness check failed: " + sanitizeDiagnostic(readyErr.Error())
			}
			m.fail(c, generation, reason)
			if readyErr == nil {
				process.Stop()
				cleanupErr := waitProcessDone(process, m.removeTimeout)
				if cleanupErr == nil {
					cleanupErr = m.waitPublisherRemoved(c.cfg.RTSPPath)
				}
				c.mu.Lock()
				if c.generation == generation && c.process == process {
					if cleanupErr == nil {
						c.process, c.cancel, c.ctx = nil, nil, nil
					} else {
						c.runtime.StreamError += "; cleanup: " + cleanupErr.Error()
					}
					c.runtime.UpdatedAt = time.Now().UTC()
				}
				c.mu.Unlock()
			}
			return Runtime{}, errors.New(reason)
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.generation != generation || c.runtime.StreamState != "STREAMING" || c.process != process {
			return c.runtime, errors.New("camera publisher lifecycle changed during readiness check")
		}
		return result, nil
	}
	if c.runtime.StreamState == "STOPPING" {
		done := c.stopDone
		c.mu.Unlock()
		if done != nil {
			<-done
		}
		return m.Start(context.Background(), id)
	}
	if c.runtime.StreamState == "STARTING" {
		done := c.startDone
		c.mu.Unlock()
		if done != nil {
			<-done
		}
		state, err := m.Status(id)
		if err != nil {
			return Runtime{}, err
		}
		if state.StreamState != "STREAMING" {
			return state, errors.New("camera stream did not reach streaming state")
		}
		return state, nil
	}
	if c.runtime.StreamState == "FAILED" {
		if c.process != nil {
			select {
			case <-c.process.Done():
			default:
				c.mu.Unlock()
				return Runtime{}, errors.New("previous publisher process is still shutting down")
			}
		}
		generation := c.generation
		c.mu.Unlock()
		checkCtx, cancel := context.WithTimeout(ctx, time.Second)
		ready, readyErr := m.ready(checkCtx, c.cfg.RTSPPath)
		cancel()
		if err := ctx.Err(); err != nil {
			return Runtime{}, err
		}
		if readyErr != nil || ready {
			return Runtime{}, errors.New("previous MediaMTX publisher cleanup is incomplete")
		}
		c.mu.Lock()
		if c.generation != generation || c.runtime.StreamState != "FAILED" {
			c.mu.Unlock()
			return m.Start(context.Background(), id)
		}
	}
	c.generation++
	generation := c.generation
	producerCtx, cancel := context.WithCancel(context.Background())
	c.ctx, c.cancel, c.process = producerCtx, cancel, nil
	startDone := make(chan struct{})
	c.startDone = startDone
	c.runtime = Runtime{CameraID: id, State: "online", StreamState: "STARTING", UpdatedAt: time.Now().UTC()}
	c.mu.Unlock()
	preflightCtx, preflightCancel := context.WithTimeout(ctx, time.Second)
	preflightReady, preflightErr := m.ready(preflightCtx, c.cfg.RTSPPath)
	preflightCancel()
	if ctx.Err() != nil {
		reason := "publisher startup canceled: " + sanitizeDiagnostic(ctx.Err().Error())
		m.fail(c, generation, reason)
		cancel()
		c.mu.Lock()
		if c.generation == generation {
			c.cancel, c.ctx = nil, nil
		}
		c.mu.Unlock()
		m.finishStart(c, startDone)
		return Runtime{}, ctx.Err()
	}
	if preflightErr != nil || preflightReady {
		reason := "MediaMTX path is already published before startup"
		if preflightErr != nil {
			reason = "MediaMTX path readiness could not be confirmed before startup: " + sanitizeDiagnostic(preflightErr.Error())
		}
		m.fail(c, generation, reason)
		cancel()
		c.mu.Lock()
		if c.generation == generation {
			c.cancel, c.ctx = nil, nil
		}
		c.mu.Unlock()
		m.finishStart(c, startDone)
		return Runtime{}, errors.New(reason)
	}

	target := m.config.RTSPBaseURL + "/" + c.cfg.RTSPPath
	if m.config.MediaMTXPublisherUsername != "" && m.config.MediaMTXPublisherPassword != "" {
		targetURL, parseErr := url.Parse(target)
		if parseErr != nil {
			return Runtime{}, errors.New("configured MediaMTX publishing URL is invalid")
		}
		targetURL.User = url.UserPassword(m.config.MediaMTXPublisherUsername, m.config.MediaMTXPublisherPassword)
		target = targetURL.String()
	}
	process, err := m.factory(producerCtx, c.cfg, file, target)
	if err != nil {
		reason := "media producer could not start"
		if detail := sanitizeDiagnostic(err.Error()); detail != "" {
			reason += ": " + detail
		}
		m.fail(c, generation, reason)
		cancel()
		m.finishStart(c, startDone)
		return Runtime{}, &safeDiagnosticError{message: reason, cause: err}
	}
	c.mu.Lock()
	if c.generation != generation || producerCtx.Err() != nil || !c.online {
		c.mu.Unlock()
		process.Stop()
		cleanupErr := waitProcessDone(process, m.removeTimeout)
		if cleanupErr == nil {
			cleanupErr = m.waitPublisherRemoved(c.cfg.RTSPPath)
		}
		m.finishStart(c, startDone)
		if cleanupErr != nil {
			return Runtime{}, fmt.Errorf("camera stream start was cancelled; cleanup: %w", cleanupErr)
		}
		return Runtime{}, errors.New("camera stream start was cancelled")
	}
	c.process = process
	c.mu.Unlock()
	go m.watch(c, generation, producerCtx, process)

	deadline := time.NewTimer(m.startupTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-process.Done():
			_, result, err := m.handleStartupPublisherExit(c, generation, process, startDone)
			return result, err
		case <-producerCtx.Done():
			if handled, result, err := m.handleStartupPublisherExit(c, generation, process, startDone); handled {
				return result, err
			}
			m.finishStart(c, startDone)
			return Runtime{}, errors.New("camera stream start was cancelled")
		case <-ctx.Done():
			if handled, result, err := m.handleStartupPublisherExit(c, generation, process, startDone); handled {
				return result, err
			}
			return m.abortStartup(c, generation, process, cancel, startDone, ctx.Err())
		case <-deadline.C:
			if handled, result, err := m.handleStartupPublisherExit(c, generation, process, startDone); handled {
				return result, err
			}
			cancel()
			process.Stop()
			cleanupErr := waitProcessDone(process, m.removeTimeout)
			if cleanupErr == nil {
				cleanupErr = m.waitPublisherRemoved(c.cfg.RTSPPath)
			}
			reason := "MediaMTX publisher did not become ready"
			if cleanupErr != nil {
				reason += "; cleanup: " + cleanupErr.Error()
			}
			m.fail(c, generation, reason)
			c.mu.Lock()
			if c.generation == generation && cleanupErr == nil {
				c.process, c.cancel, c.ctx = nil, nil, nil
			}
			c.mu.Unlock()
			m.finishStart(c, startDone)
			return Runtime{}, errors.New(reason)
		case <-ticker.C:
			if handled, result, err := m.handleStartupPublisherExit(c, generation, process, startDone); handled {
				return result, err
			}
			ready, readyErr := m.ready(producerCtx, c.cfg.RTSPPath)
			if readyErr != nil {
				continue
			}
			if ready {
				if handled, result, err := m.handleStartupPublisherExit(c, generation, process, startDone); handled {
					return result, err
				}
				c.mu.Lock()
				if c.generation != generation || producerCtx.Err() != nil || ctx.Err() != nil || !c.online {
					c.mu.Unlock()
					if ctx.Err() != nil && producerCtx.Err() == nil {
						return m.abortStartup(c, generation, process, cancel, startDone, ctx.Err())
					}
					m.finishStart(c, startDone)
					return Runtime{}, errors.New("camera stream start was cancelled")
				}
				c.runtime.StreamState, c.runtime.Streaming, c.runtime.StreamError, c.runtime.UpdatedAt = "STREAMING", true, "", time.Now().UTC()
				result := c.runtime
				c.mu.Unlock()
				m.finishStart(c, startDone)
				return result, nil
			}
		}
	}
}

// handleStartupPublisherExit gives an observed publisher exit precedence over
// watcher cancellation, but only while this startup generation still owns the
// camera lifecycle. Stop invalidates the generation before canceling the
// producer, so an intentional stop remains cancellation rather than failure.
func (m *Manager) handleStartupPublisherExit(c *cameraState, generation uint64, process Process, startDone chan struct{}) (bool, Runtime, error) {
	select {
	case <-process.Done():
	default:
		return false, Runtime{}, nil
	}

	failure := processFailureError("media producer exited before MediaMTX became ready", process.Err())
	reason := failure.Error()
	c.mu.Lock()
	if c.generation != generation || c.runtime.StreamState == "STOPPING" {
		c.mu.Unlock()
		m.finishStart(c, startDone)
		return true, Runtime{}, errors.New("camera stream start was cancelled")
	}
	c.runtime.Streaming = false
	c.runtime.StreamState = "FAILED"
	c.runtime.StreamError = reason
	c.runtime.UpdatedAt = time.Now().UTC()
	// Transfer cancellation ownership from the watcher to this startup path.
	// Whichever goroutine takes c.cancel first is the only one that invokes it.
	cancel := c.cancel
	c.cancel = nil
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if cleanupErr := m.waitPublisherRemoved(c.cfg.RTSPPath); cleanupErr != nil {
		reason += "; cleanup: " + cleanupErr.Error()
		failure = &safeDiagnosticError{message: reason, cause: process.Err()}
		c.mu.Lock()
		if c.generation == generation && c.runtime.StreamState == "FAILED" {
			c.runtime.StreamError = reason
			c.runtime.UpdatedAt = time.Now().UTC()
		}
		c.mu.Unlock()
	} else {
		c.mu.Lock()
		if c.generation == generation && c.process == process && c.runtime.StreamState == "FAILED" {
			c.process, c.ctx = nil, nil
		}
		c.mu.Unlock()
	}
	m.finishStart(c, startDone)
	return true, Runtime{}, failure
}

func (m *Manager) abortStartup(c *cameraState, generation uint64, process Process, cancel context.CancelFunc, startDone chan struct{}, cause error) (Runtime, error) {
	if cancel != nil {
		cancel()
	}
	process.Stop()
	cleanupErr := waitProcessDone(process, m.removeTimeout)
	if cleanupErr == nil {
		cleanupErr = m.waitPublisherRemoved(c.cfg.RTSPPath)
	}
	reason := "publisher startup canceled: " + sanitizeDiagnostic(cause.Error())
	if cleanupErr != nil {
		reason += "; cleanup: " + cleanupErr.Error()
	}
	m.fail(c, generation, reason)
	c.mu.Lock()
	if c.generation == generation && cleanupErr == nil {
		c.process, c.cancel, c.ctx = nil, nil, nil
	}
	c.mu.Unlock()
	m.finishStart(c, startDone)
	if cleanupErr != nil {
		return Runtime{}, &safeDiagnosticError{message: reason, cause: cause}
	}
	return Runtime{}, fmt.Errorf("publisher startup canceled: %w", cause)
}

func (m *Manager) Stop(id string) (Runtime, error) {
	c, ok := m.cameras[id]
	if !ok {
		return Runtime{}, ErrNotFound
	}
	c.mu.Lock()
	if c.runtime.StreamState == "STOPPING" {
		done := c.stopDone
		c.mu.Unlock()
		if done != nil {
			<-done
		}
		return m.Status(id)
	}
	c.generation++
	generation := c.generation
	c.runtime.StreamState, c.runtime.Streaming, c.runtime.UpdatedAt = "STOPPING", false, time.Now().UTC()
	process, cancel := c.process, c.cancel
	startDone := c.startDone
	stopDone := make(chan struct{})
	c.stopDone = stopDone
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	var cleanupErr error
	if process != nil {
		process.Stop()
		cleanupErr = waitProcessDone(process, m.removeTimeout)
	}
	if cleanupErr == nil {
		cleanupErr = m.waitPublisherRemoved(c.cfg.RTSPPath)
	}
	if startDone != nil {
		if err := waitChannel(startDone, m.startupTimeout+m.removeTimeout); cleanupErr == nil {
			cleanupErr = err
		}
	}
	c.mu.Lock()
	if c.generation == generation {
		if cleanupErr == nil {
			state := "online"
			if !c.online {
				state = "offline"
			}
			c.process, c.cancel, c.ctx = nil, nil, nil
			c.runtime.State, c.runtime.StreamState, c.runtime.Streaming, c.runtime.UpdatedAt = state, "STOPPED", false, time.Now().UTC()
			c.runtime.StreamError = ""
		} else {
			c.runtime.StreamState, c.runtime.Streaming = "FAILED", false
			c.runtime.StreamError = "publisher cleanup failed: " + cleanupErr.Error()
		}
		c.runtime.UpdatedAt = time.Now().UTC()
	}
	result := c.runtime
	c.stopDone = nil
	c.mu.Unlock()
	close(stopDone)
	return result, cleanupErr
}

func (m *Manager) SetFault(id, action string) (Runtime, error) {
	c, ok := m.cameras[id]
	if !ok {
		return Runtime{}, ErrNotFound
	}
	switch action {
	case "offline":
		c.mu.Lock()
		c.online = false
		c.mu.Unlock()
		return m.StopAndOffline(c)
	case "online", "recover":
		c.mu.Lock()
		c.online = true
		c.runtime.State = "online"
		if action == "recover" && c.runtime.StreamState != "STREAMING" && c.runtime.StreamState != "STARTING" && c.runtime.StreamState != "STOPPING" {
			c.runtime.StreamState = "STOPPED"
			c.runtime.Streaming = false
			c.runtime.StreamError = ""
		}
		c.runtime.UpdatedAt = time.Now().UTC()
		result := c.runtime
		c.mu.Unlock()
		return result, nil
	case "interrupt":
		return m.interrupt(id)
	default:
		return Runtime{}, errors.New("unsupported lab fault action")
	}
}

func (m *Manager) interrupt(id string) (Runtime, error) {
	c := m.cameras[id]
	c.mu.Lock()
	if c.runtime.StreamState == "STOPPING" {
		done := c.stopDone
		c.mu.Unlock()
		if done != nil {
			<-done
		}
		return m.Status(id)
	}
	c.generation++
	generation := c.generation
	c.runtime.StreamState, c.runtime.Streaming = "STOPPING", false
	c.runtime.UpdatedAt = time.Now().UTC()
	process, cancel, startDone := c.process, c.cancel, c.startDone
	stopDone := make(chan struct{})
	c.stopDone = stopDone
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	var cleanupErr error
	if process != nil {
		process.Stop()
		cleanupErr = waitProcessDone(process, m.removeTimeout)
	}
	if cleanupErr == nil {
		cleanupErr = m.waitPublisherRemoved(c.cfg.RTSPPath)
	}
	if startDone != nil {
		if err := waitChannel(startDone, m.startupTimeout+m.removeTimeout); cleanupErr == nil {
			cleanupErr = err
		}
	}
	c.mu.Lock()
	if c.generation == generation {
		c.runtime.State = "online"
		c.runtime.StreamState, c.runtime.Streaming = "FAILED", false
		c.runtime.StreamError = "simulated stream interruption"
		if cleanupErr == nil {
			c.process, c.cancel, c.ctx = nil, nil, nil
		} else {
			c.runtime.StreamError = "publisher cleanup failed: " + cleanupErr.Error()
		}
		c.runtime.UpdatedAt = time.Now().UTC()
	}
	result := c.runtime
	c.stopDone = nil
	c.mu.Unlock()
	close(stopDone)
	return result, cleanupErr
}

func (m *Manager) StopAndOffline(c *cameraState) (Runtime, error) {
	c.mu.Lock()
	c.online = false
	c.mu.Unlock()
	result, err := m.Stop(c.cfg.ID)
	c.mu.Lock()
	c.online = false
	c.runtime.State = "offline"
	result = c.runtime
	c.mu.Unlock()
	return result, err
}

func (m *Manager) watch(c *cameraState, generation uint64, ctx context.Context, process Process) {
	<-process.Done()
	err := process.Err()
	c.mu.Lock()
	if c.generation != generation {
		c.mu.Unlock()
		return
	}
	cancel := c.cancel
	c.process, c.cancel, c.ctx = nil, nil, nil
	if ctx.Err() != nil {
		if !c.online {
			c.runtime.State = "offline"
		}
		if c.runtime.StreamState == "STOPPING" {
			c.runtime.StreamState = "STOPPED"
		}
		c.runtime.Streaming = false
	} else {
		prefix := "media producer exited unexpectedly"
		if c.runtime.StreamState == "STARTING" {
			prefix = "media producer exited before MediaMTX became ready"
		}
		c.runtime.Streaming, c.runtime.StreamState = false, "FAILED"
		c.runtime.StreamError = processFailure(prefix, err)
	}
	c.runtime.UpdatedAt = time.Now().UTC()
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *Manager) fail(c *cameraState, generation uint64, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation != generation {
		return
	}
	c.runtime.StreamState, c.runtime.Streaming, c.runtime.StreamError, c.runtime.UpdatedAt = "FAILED", false, reason, time.Now().UTC()
}

func (m *Manager) finishStart(c *cameraState, done chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.startDone == done {
		c.startDone = nil
	}
	if done != nil {
		close(done)
	}
}

func (m *Manager) waitPublisherRemoved(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), m.removeTimeout)
	defer cancel()
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for {
		ready, err := m.ready(ctx, path)
		if err == nil && !ready {
			return nil
		}
		select {
		case <-ctx.Done():
			if err != nil {
				return fmt.Errorf("MediaMTX path removal was not confirmed: %w", err)
			}
			return errors.New("MediaMTX publisher remained ready after process shutdown")
		case <-ticker.C:
		}
	}
}

func waitProcessDone(process Process, timeout time.Duration) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-process.Done():
		return nil
	case <-timer.C:
		return errors.New("publisher process did not exit before cleanup deadline")
	}
}

func waitChannel(done <-chan struct{}, timeout time.Duration) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return nil
	case <-timer.C:
		return errors.New("camera lifecycle operation did not finish before cleanup deadline")
	}
}

func (m *Manager) mediaFile(c CameraConfig) (string, error) {
	root, err := filepath.EvalSymlinks(m.config.MediaRoot)
	if err != nil {
		return "", errors.New("configured media directory is unavailable")
	}
	file, err := filepath.EvalSymlinks(filepath.Join(root, c.VideoFile))
	if err != nil {
		return "", errors.New("configured media file is unavailable")
	}
	rel, err := filepath.Rel(root, file)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("configured media file is outside the approved directory")
	}
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return "", errors.New("configured media file is unavailable")
	}
	return file, nil
}

var ErrNotFound = errors.New("virtual camera not found")

type ffmpegProcess struct {
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	err    error
	stderr *boundedBuffer
}

func (p *ffmpegProcess) Done() <-chan struct{} { return p.done }
func (p *ffmpegProcess) Err() error            { p.mu.Lock(); defer p.mu.Unlock(); return p.err }
func (p *ffmpegProcess) Stop()                 { p.cancel() }

type boundedBuffer struct {
	mu    sync.Mutex
	limit int
	data  []byte
}

func (b *boundedBuffer) Write(value []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		return len(value), nil
	}
	if len(value) >= b.limit {
		b.data = append(b.data[:0], value[len(value)-b.limit:]...)
		return len(value), nil
	}
	if overflow := len(b.data) + len(value) - b.limit; overflow > 0 {
		copy(b.data, b.data[overflow:])
		b.data = b.data[:len(b.data)-overflow]
	}
	b.data = append(b.data, value...)
	return len(value), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(append([]byte(nil), b.data...))
}

type publisherExitError struct {
	cause    error
	exitCode int
	stderr   string
}

func (e *publisherExitError) Error() string {
	message := fmt.Sprintf("FFmpeg exited with status %d", e.exitCode)
	if e.cause != nil && !strings.Contains(e.cause.Error(), "exit status") {
		message += ": " + sanitizeDiagnostic(e.cause.Error())
	}
	if detail := sanitizeDiagnostic(e.stderr); detail != "" {
		message += ": " + detail
	}
	return message
}

func (e *publisherExitError) Unwrap() error { return e.cause }

type safeDiagnosticError struct {
	message string
	cause   error
}

func (e *safeDiagnosticError) Error() string { return e.message }
func (e *safeDiagnosticError) Unwrap() error { return e.cause }

func processFailure(prefix string, err error) string {
	if err == nil {
		return prefix
	}
	return prefix + ": " + sanitizeDiagnostic(err.Error())
}

func processFailureError(prefix string, err error) error {
	if err == nil {
		return errors.New(prefix)
	}
	return &safeDiagnosticError{message: processFailure(prefix, err), cause: err}
}

func sanitizeDiagnostic(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	// Redact common credential forms before retaining diagnostics in runtime state.
	for _, expression := range []string{
		`(?i)(authorization\s*[:=]\s*bearer\s+)[^\s,;]+`,
		`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]+`,
		`(?i)((?:password|passwd|token|secret|credential|signature|sig)\s*[=:]\s*)[^\s&,'"]+`,
	} {
		value = redactPattern(expression, value, "$1[redacted]")
	}
	// URLs may carry credentials in user-info or signed query parameters. Keep only
	// the scheme and host so connection errors remain recognizable.
	value = redactURLs(value)
	value = regexp.MustCompile(`(^|[\s'"])(?:[A-Za-z]:)?/(?:[^\s:'"<>]+/?)+`).ReplaceAllString(value, "$1[local-path]")
	if len(value) > ffmpegDiagnosticLimit {
		value = value[len(value)-ffmpegDiagnosticLimit:]
	}
	return strings.TrimSpace(value)
}

func redactPattern(expression, value, replacement string) string {
	pattern := regexp.MustCompile(expression)
	return pattern.ReplaceAllString(value, replacement)
}

func redactURLs(value string) string {
	pattern := regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://[^\s'"<>]+)`)
	return pattern.ReplaceAllStringFunc(value, func(raw string) string {
		parsed, err := url.Parse(strings.TrimRight(raw, "),.;]"))
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return "[redacted-url]"
		}
		return parsed.Scheme + "://" + parsed.Host + "/[redacted]"
	})
}

func launchFFmpeg(ctx context.Context, camera CameraConfig, file, target string) (Process, error) {
	probe := ffmpegcmd.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "stream=codec_type", "-of", "default=noprint_wrappers=1:nokey=1", file)
	probeStderr := &boundedBuffer{limit: ffmpegDiagnosticLimit}
	probe.Stderr = probeStderr
	out, err := probe.Output()
	hasVideo, hasAudio := mediaStreamTypes(string(out))
	if err != nil || !hasVideo {
		cause := err
		if cause == nil {
			cause = errors.New("video stream not found")
		}
		reason := "configured media has no readable video stream"
		if detail := sanitizeDiagnostic(probeStderr.String()); detail != "" {
			reason += ": " + detail
		}
		return nil, &safeDiagnosticError{message: reason, cause: cause}
	}
	args := ffmpegArgs(camera, file, target, hasAudio)
	procCtx, cancel := context.WithCancel(ctx)
	cmd := ffmpegcmd.CommandContext(procCtx, "ffmpeg", args...)
	// Keep a bounded stderr tail so codec/input/publisher failures are diagnosable.
	cmd.Stdout = nil
	stderr := &boundedBuffer{limit: ffmpegDiagnosticLimit}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("FFmpeg could not start: %w", err)
	}
	process := &ffmpegProcess{cancel: cancel, done: make(chan struct{}), stderr: stderr}
	go func() {
		err := cmd.Wait()
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			err = &publisherExitError{cause: err, exitCode: exitErr.ExitCode(), stderr: stderr.String()}
		} else if err != nil {
			err = fmt.Errorf("FFmpeg process failed: %w", err)
		}
		process.mu.Lock()
		process.err = err
		process.mu.Unlock()
		close(process.done)
	}()
	return process, nil
}

func mediaStreamTypes(output string) (hasVideo, hasAudio bool) {
	for _, streamType := range strings.Fields(output) {
		switch streamType {
		case "video":
			hasVideo = true
		case "audio":
			hasAudio = true
		}
	}
	return hasVideo, hasAudio
}

func ffmpegArgs(camera CameraConfig, file, target string, hasAudio bool) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-stream_loop", "-1", "-re", "-i", file}
	if !hasAudio {
		args = append(args, "-f", "lavfi", "-i", "anullsrc=channel_layout=mono:sample_rate=8000")
	}
	args = append(args, "-map", "0:v:0")
	if hasAudio {
		args = append(args, "-map", "0:a:0")
	} else {
		args = append(args, "-map", "1:a:0")
	}
	filter := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,fps=%d,format=yuv420p", camera.Width, camera.Height, camera.Width, camera.Height, camera.FPS)
	args = append(args, "-vf", filter, "-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-g", fmt.Sprint(camera.FPS*2), "-c:a", "pcm_mulaw", "-ar", "8000", "-ac", "1", "-f", "rtsp", "-rtsp_transport", "tcp", target)
	return args
}

func newMediaMTXReadiness(base string, credentials ...string) readinessCheck {
	client := &http.Client{Timeout: 1 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(ctx context.Context, path string) (bool, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/v3/paths/get/"+url.PathEscape(path), nil)
		if err != nil {
			return false, err
		}
		if len(credentials) == 2 && credentials[0] != "" && credentials[1] != "" {
			req.SetBasicAuth(credentials[0], credentials[1])
		}
		resp, err := client.Do(req)
		if err != nil {
			return false, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return false, nil
		}
		var payload struct {
			Ready bool `json:"ready"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 4096)).Decode(&payload) != nil {
			return false, errors.New("invalid MediaMTX response")
		}
		return payload.Ready, nil
	}
}
