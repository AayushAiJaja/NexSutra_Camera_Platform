package cameratalkback

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

var ErrTalkbackActive = errors.New("talkback already active for this camera")

// Coordinator owns at most one local talkback session for each camera ID.
// It is lab-only orchestration and is intentionally not wired into public APIs.
type Coordinator struct {
	mu      sync.Mutex
	active  map[string]*Session
	newPub  func(context.Context, Config) (*publisher, error)
	newRecv func(context.Context, Config, SpeakerSink) (*receiver, error)
}

func NewCoordinator() *Coordinator {
	return &Coordinator{active: make(map[string]*Session), newPub: newPublisher, newRecv: newReceiver}
}

// TryPublisher and TryReceiver are used by the isolated lab's negative-path
// authorization smoke checks. A nil result means the operation was accepted.
func TryPublisher(ctx context.Context, config Config) error {
	p, err := newPublisher(ctx, config)
	if err != nil {
		return err
	}
	stableUntil := time.NewTimer(2 * time.Second)
	check := time.NewTicker(20 * time.Millisecond)
	defer stableUntil.Stop()
	defer check.Stop()
	for {
		if state := p.pc.ConnectionState(); state == webrtc.PeerConnectionStateFailed || state == webrtc.PeerConnectionStateClosed || state == webrtc.PeerConnectionStateDisconnected {
			_ = p.stop(context.Background())
			return fmt.Errorf("%w: WHIP session closed before publication became active", ErrPathUnavailable)
		}
		select {
		case <-ctx.Done():
			_ = p.stop(context.Background())
			return ctx.Err()
		case <-stableUntil.C:
			goto stable
		case <-check.C:
		}
	}
stable:
	stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return p.stop(stopCtx)
}

func TryReceiver(ctx context.Context, config Config) error {
	r, err := newReceiver(ctx, config, NewMemorySpeaker(8000))
	if err != nil {
		return err
	}
	trackTimer := time.NewTimer(2 * time.Second)
	defer trackTimer.Stop()
	select {
	case <-r.started:
	case <-r.trackErr:
		_ = r.stop(context.Background())
		return fmt.Errorf("%w: WHEP session closed before audio arrived", ErrPathUnavailable)
	case <-trackTimer.C:
		_ = r.stop(context.Background())
		return fmt.Errorf("%w: no audio track arrived over WHEP", ErrPathUnavailable)
	case <-ctx.Done():
		_ = r.stop(context.Background())
		return ctx.Err()
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return r.stop(stopCtx)
}

type Session struct {
	owner     *Coordinator
	cameraID  string
	ctx       context.Context
	cancel    context.CancelFunc
	publisher *publisher
	receiver  *receiver
	startedAt time.Time
	stopOnce  sync.Once
	mu        sync.Mutex
	stopErr   error
	done      chan error
	doneOnce  sync.Once
}

// Receive captures one bounded WHEP audio session into a speaker sink. It is
// used by the isolated browser-microphone lab and keeps receiver lifecycle
// cleanup inside this package.
func Receive(ctx context.Context, config Config, sink SpeakerSink, duration time.Duration) (Stats, error) {
	if duration <= 0 || duration > time.Minute {
		return Stats{}, errors.New("capture duration must be between 1ns and 1m")
	}
	r, err := newReceiver(ctx, config, sink)
	if err != nil {
		return Stats{}, err
	}
	cleanup := func() error {
		stopCtx, cancel := context.WithTimeout(context.Background(), config.timeout())
		defer cancel()
		return r.stop(stopCtx)
	}
	fail := func(cause error) (Stats, error) {
		if cleanupErr := cleanup(); cleanupErr != nil {
			cause = errors.Join(cause, fmt.Errorf("WHEP receiver cleanup failed: %w", cleanupErr))
		}
		return r.snapshot(), cause
	}
	packetCtx, cancelPacket := context.WithTimeout(ctx, config.timeout())
	err = r.waitPackets(packetCtx, 1)
	cancelPacket()
	if err != nil {
		return fail(fmt.Errorf("no decoded audio arrived: %w", err))
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
	case err := <-r.trackErr:
		return fail(fmt.Errorf("WHEP audio receive failed: %w", err))
	case <-r.done:
		return fail(errors.New("WHEP audio track ended unexpectedly"))
	case <-ctx.Done():
		return fail(ctx.Err())
	}
	if err := cleanup(); err != nil {
		return r.snapshot(), fmt.Errorf("stop WHEP receiver: %w", err)
	}
	stats := r.snapshot()
	settle := time.NewTimer(100 * time.Millisecond)
	<-settle.C
	if afterStop := r.snapshot(); afterStop.Speaker.Samples != stats.Speaker.Samples {
		return afterStop, errors.New("speaker samples advanced after WHEP receiver cleanup")
	}
	if stats.ReceiverPackets == 0 || stats.Speaker.Samples == 0 {
		return stats, errors.New("WHEP receiver stopped without decoded speaker samples")
	}
	return stats, nil
}

// Observe keeps one WHEP receiver open and reports decoded speaker snapshots
// until duration expires. Speaker.WindowRMS represents the latest 20 ms of
// PCM, allowing the lab to distinguish gated silence from talk intervals.
func Observe(ctx context.Context, config Config, sink SpeakerSink, duration, interval time.Duration, onSnapshot func(Stats) error) (err error) {
	if duration <= 0 || duration > time.Minute || interval <= 0 || interval > time.Second {
		return errors.New("observation duration must be 1ns..1m and interval 1ns..1s")
	}
	if onSnapshot == nil {
		return errors.New("snapshot callback is required")
	}
	r, err := newReceiver(ctx, config, sink)
	if err != nil {
		return err
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), config.timeout())
		defer cancel()
		if cleanupErr := r.stop(stopCtx); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("WHEP observer cleanup failed: %w", cleanupErr))
		}
	}()
	// Do not wait for the first RTP packet here: a conforming gated publisher
	// may send no media while idle. The observer remains ready to detect the
	// first packet after the user presses Talk.
	started := time.Now()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case trackErr := <-r.trackErr:
			return fmt.Errorf("WHEP observer audio failed: %w", trackErr)
		case <-r.done:
			return errors.New("WHEP observer track ended unexpectedly")
		case <-ticker.C:
			if err := onSnapshot(r.snapshot()); err != nil {
				return fmt.Errorf("emit WHEP observer snapshot: %w", err)
			}
			if time.Since(started) >= duration {
				return nil
			}
		}
	}
}

func (c *Coordinator) Start(ctx context.Context, config Config, sink SpeakerSink) (*Session, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if sink == nil {
		return nil, errors.New("speaker sink is required")
	}
	c.mu.Lock()
	if c.active[config.CameraID] != nil {
		c.mu.Unlock()
		return nil, ErrTalkbackActive
	}
	sessionCtx, cancel := context.WithCancel(context.Background())
	session := &Session{owner: c, cameraID: config.CameraID, ctx: sessionCtx, cancel: cancel}
	c.active[config.CameraID] = session
	c.mu.Unlock()

	failed := func(err error) (*Session, error) {
		if cleanupErr := session.Stop(context.Background()); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("cleanup after talkback startup failure: %w", cleanupErr))
		}
		return nil, err
	}
	setupCtx, cancelSetup := context.WithCancel(sessionCtx)
	stopCaller := context.AfterFunc(ctx, cancelSetup)
	defer func() { stopCaller(); cancelSetup() }()
	pub, err := c.newPub(setupCtx, config)
	if err != nil {
		return failed(err)
	}
	session.publisher = pub
	recv, err := c.openReceiver(setupCtx, config, sink)
	if err != nil {
		return failed(err)
	}
	session.receiver = recv
	waitCtx, waitCancel := context.WithTimeout(setupCtx, config.timeout())
	defer waitCancel()
	if err := recv.waitPackets(waitCtx, 20); err != nil {
		return failed(err)
	}
	if err := ctx.Err(); err != nil {
		return failed(err)
	}
	session.startedAt = time.Now().UTC()
	session.done = make(chan error, 1)
	go session.monitor()
	return session, nil
}

func (c *Coordinator) openReceiver(ctx context.Context, config Config, sink SpeakerSink) (*receiver, error) {
	deadline := time.NewTimer(config.timeout())
	defer deadline.Stop()
	backoff := 50 * time.Millisecond
	for {
		receiver, err := c.newRecv(ctx, config, sink)
		if err == nil {
			return receiver, nil
		}
		var status *HTTPStatusError
		if !errors.As(err, &status) || status.Code != http.StatusNotFound {
			return nil, err
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-deadline.C:
			timer.Stop()
			return nil, fmt.Errorf("MediaMTX talkback path did not become readable before timeout: %w", err)
		case <-timer.C:
		}
		if backoff < 400*time.Millisecond {
			backoff *= 2
		}
	}
}

func (s *Session) Stats() Stats {
	result := Stats{CameraID: s.cameraID, Codec: CodecPCMU, SampleRate: CodecClockRate, Channels: 1}
	if s.publisher != nil {
		pub := s.publisher.snapshot()
		result.Path = pub.Path
		result.PublisherPackets = pub.PublisherPackets
		result.PublisherBytes = pub.PublisherBytes
	}
	if s.receiver != nil {
		recv := s.receiver.snapshot()
		result.ReceiverPackets = recv.ReceiverPackets
		result.ReceiverBytes = recv.ReceiverBytes
		result.SequenceLoss = recv.SequenceLoss
		result.MalformedPackets = recv.MalformedPackets
		result.Speaker = recv.Speaker
	}
	return result
}

func (s *Session) Duration() time.Duration { return time.Since(s.startedAt) }

func (s *Session) Done() <-chan error { return s.done }

func (s *Session) monitor() {
	var failure error
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for failure == nil {
		select {
		case <-s.ctx.Done():
			return
		case failure = <-s.publisher.failure:
		case failure = <-s.receiver.trackErr:
		case <-s.receiver.done:
			failure = errors.New("WHEP audio track ended unexpectedly")
		case <-s.publisher.done:
			failure = errors.New("WHIP audio producer stopped unexpectedly")
		case <-ticker.C:
			last := s.receiver.lastPacketAt.Load()
			if last > 0 && time.Since(time.Unix(0, last)) > 3*time.Second {
				failure = errors.New("WHEP audio packet timeout")
			}
		}
	}
	if failure == nil || s.ctx.Err() != nil {
		return
	}
	s.doneOnce.Do(func() { s.done <- failure; close(s.done) })
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.Stop(cleanupCtx)
}

func (s *Session) Stop(ctx context.Context) error {
	s.stopOnce.Do(func() {
		s.cancel()
		var first error
		if s.receiver != nil {
			if err := s.receiver.stop(ctx); err != nil {
				first = err
			}
		}
		if s.publisher != nil {
			if err := s.publisher.stop(ctx); err != nil && first == nil {
				first = err
			}
		}
		s.mu.Lock()
		s.stopErr = first
		s.mu.Unlock()
		if s.done != nil {
			s.doneOnce.Do(func() { close(s.done) })
		}
		if s.owner != nil {
			s.owner.mu.Lock()
			if s.owner.active[s.cameraID] == s {
				delete(s.owner.active, s.cameraID)
			}
			s.owner.mu.Unlock()
		}
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopErr
}
