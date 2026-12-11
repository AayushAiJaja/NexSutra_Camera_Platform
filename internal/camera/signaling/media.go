package cameralink

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

const mediaStartupTimeout = 5 * time.Second
const mediaStopTimeout = 3 * time.Second

type mediaRunner func(context.Context, *webrtc.TrackLocalStaticSample, *webrtc.TrackLocalStaticSample, func(error)) error

type mediaSnapshot struct {
	Streaming bool   `json:"streaming"`
	State     string `json:"stream_state"`
	Error     string `json:"stream_error,omitempty"`
}

type mediaController struct {
	mu         sync.Mutex
	operations chan struct{}
	runner     mediaRunner
	source     videoSourceFactory
	runAudio   audioSourceRunner
	video      *webrtc.TrackLocalStaticSample
	audio      *webrtc.TrackLocalStaticSample
	state      string
	streaming  bool
	err        string
	generation uint64
	cancel     context.CancelFunc
	done       chan struct{}
	report     func(mediaSnapshot)
}

func newMediaController(runner mediaRunner, video, audio *webrtc.TrackLocalStaticSample, report func(mediaSnapshot)) *mediaController {
	operations := make(chan struct{}, 1)
	operations <- struct{}{}
	return &mediaController{operations: operations, runner: runner, video: video, audio: audio, state: "STOPPED", report: report}
}

func newMediaControllerWithVideoSource(source videoSourceFactory, runAudio audioSourceRunner, video, audio *webrtc.TrackLocalStaticSample, report func(mediaSnapshot)) *mediaController {
	m := newMediaController(nil, video, audio, report)
	m.source, m.runAudio = source, runAudio
	return m
}

func (m *mediaController) acquireOperation(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-m.operations:
		return nil
	}
}

func (m *mediaController) releaseOperation() { m.operations <- struct{}{} }

func (m *mediaController) snapshotLocked() mediaSnapshot {
	return mediaSnapshot{Streaming: m.streaming, State: m.state, Error: m.err}
}

func (m *mediaController) Snapshot() mediaSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}

func (m *mediaController) publish(snapshot mediaSnapshot) {
	if m.report != nil {
		m.report(snapshot)
	}
}

func (m *mediaController) Start(parent context.Context) error {
	if err := m.acquireOperation(parent); err != nil {
		return err
	}
	defer m.releaseOperation()
	m.mu.Lock()
	if m.state == "STREAMING" {
		m.mu.Unlock()
		return nil
	}
	if m.state == "STARTING" || m.state == "STOPPING" {
		m.mu.Unlock()
		return errors.New("media producer transition is already in progress")
	}
	m.generation++
	generation := m.generation
	ctx, cancel := context.WithCancel(parent)
	ready := make(chan error, 1)
	done := make(chan struct{})
	m.cancel = cancel
	m.done = done
	m.state = "STARTING"
	m.streaming = false
	m.err = ""
	snapshot := m.snapshotLocked()
	m.mu.Unlock()
	m.publish(snapshot)

	go func() {
		signaled := sync.Once{}
		readyCallback := func(err error) { signaled.Do(func() { ready <- err }) }
		var err error
		if m.source != nil {
			err = runVideoSourceWithAudio(ctx, m.source, m.video, m.audio, m.runAudio, readyCallback)
		} else if m.runner != nil {
			err = m.runner(ctx, m.video, m.audio, readyCallback)
		} else {
			err = errors.New("media producer is unavailable")
			readyCallback(err)
		}
		readyCallback(err)
		m.mu.Lock()
		if generation == m.generation {
			switch {
			case m.state == "STOPPING" || (ctx.Err() != nil && m.state != "FAILED"):
				m.state = "STOPPED"
				m.streaming = false
			case m.state == "FAILED":
				m.streaming = false
			case err != nil:
				m.state = "FAILED"
				m.streaming = false
				m.err = "media source failed"
			default:
				m.state = "FAILED"
				m.streaming = false
				m.err = "media source ended unexpectedly"
			}
			snapshot = m.snapshotLocked()
		}
		close(done)
		m.mu.Unlock()
		m.publish(snapshot)
	}()

	timer := time.NewTimer(mediaStartupTimeout)
	defer timer.Stop()
	select {
	case err := <-ready:
		if err != nil {
			message := "media source failed"
			var safeErr *safeMediaStartError
			if errors.As(err, &safeErr) {
				message = safeErr.message
			}
			m.markFailed(generation, cancel, done, message)
			return errors.New(message)
		}
		m.mu.Lock()
		if generation != m.generation || m.state != "STARTING" {
			err := m.err
			m.mu.Unlock()
			if err == "" {
				return errors.New("media producer stopped during startup")
			}
			return errors.New(err)
		}
		m.state = "STREAMING"
		m.streaming = true
		snapshot := m.snapshotLocked()
		m.mu.Unlock()
		m.publish(snapshot)
		return nil
	case <-timer.C:
		m.markFailed(generation, cancel, done, "media source startup timed out")
		return errors.New("media source startup timed out")
	case <-parent.Done():
		m.markFailed(generation, cancel, done, "media source startup canceled")
		return parent.Err()
	}
}

func (m *mediaController) markFailed(generation uint64, cancel context.CancelFunc, done <-chan struct{}, message string) {
	m.mu.Lock()
	if generation == m.generation {
		m.state = "FAILED"
		m.streaming = false
		m.err = message
	}
	snapshot := m.snapshotLocked()
	m.mu.Unlock()
	cancel()
	select {
	case <-done:
	case <-time.After(mediaStopTimeout):
	}
	m.publish(snapshot)
}

func (m *mediaController) Stop(ctx context.Context) error {
	if err := m.acquireOperation(ctx); err != nil {
		return err
	}
	defer m.releaseOperation()
	m.mu.Lock()
	if m.state == "STOPPED" {
		m.mu.Unlock()
		return nil
	}
	if m.state == "FAILED" && m.done == nil {
		m.state = "STOPPED"
		m.streaming = false
		m.err = ""
		snapshot := m.snapshotLocked()
		m.mu.Unlock()
		m.publish(snapshot)
		return nil
	}
	m.state = "STOPPING"
	m.streaming = false
	cancel, done := m.cancel, m.done
	snapshot := m.snapshotLocked()
	m.mu.Unlock()
	m.publish(snapshot)
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(mediaStopTimeout):
			return errors.New("media producer did not stop promptly")
		}
	}
	m.mu.Lock()
	if m.state == "STOPPING" {
		m.state = "STOPPED"
		m.streaming = false
		m.err = ""
	}
	m.cancel = nil
	m.done = nil
	snapshot = m.snapshotLocked()
	m.mu.Unlock()
	m.publish(snapshot)
	return nil
}
