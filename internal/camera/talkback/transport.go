package cameratalkback

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

const (
	CodecPCMU      = "audio/PCMU"
	CodecClockRate = 8000
	packetDuration = 20 * time.Millisecond
	defaultTimeout = 8 * time.Second
	maxSDPBytes    = 1 << 20
)

type Config struct {
	CameraID       string
	Path           string
	BaseURL        string
	Username       string
	Password       string
	ReaderUsername string
	ReaderPassword string
	Timeout        time.Duration
}

type HTTPStatusError struct {
	Method string
	Code   int
}

var ErrPathUnavailable = errors.New("MediaMTX did not expose the requested talkback path")

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("MediaMTX rejected %s with HTTP %d", e.Method, e.Code)
}

func IsAuthorizationRejected(err error) bool {
	var status *HTTPStatusError
	return errors.As(err, &status) && (status.Code == http.StatusUnauthorized || status.Code == http.StatusForbidden)
}

func IsPathAccessRejected(err error) bool {
	var status *HTTPStatusError
	return errors.Is(err, ErrPathUnavailable) || (errors.As(err, &status) && (status.Code == http.StatusBadRequest || status.Code == http.StatusUnauthorized || status.Code == http.StatusForbidden || status.Code == http.StatusNotFound))
}

func (c Config) Validate() error {
	if c.CameraID == "" || c.Path == "" || strings.Contains(c.Path, "..") || strings.HasPrefix(c.Path, "/") || strings.HasSuffix(c.Path, "/") {
		return errors.New("camera ID and relative talkback path are required")
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("MediaMTX URL must be an absolute HTTP(S) URL without embedded credentials or query")
	}
	if c.Username == "" || c.Password == "" || c.ReaderUsername == "" || c.ReaderPassword == "" {
		return errors.New("separate scoped lab publisher and reader credentials are required")
	}
	return nil
}

func (c Config) reader() Config {
	c.Username, c.Password = c.ReaderUsername, c.ReaderPassword
	return c
}

func (c Config) timeout() time.Duration {
	if c.Timeout <= 0 {
		return defaultTimeout
	}
	return c.Timeout
}

func (c Config) endpoint(kind string) string {
	return strings.TrimRight(c.BaseURL, "/") + "/" + c.Path + "/" + kind
}

func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: defaultTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func newPeerConnection() (*webrtc.PeerConnection, error) {
	engine := &webrtc.MediaEngine{}
	if err := engine.RegisterDefaultCodecs(); err != nil {
		return nil, fmt.Errorf("register WebRTC codecs: %w", err)
	}
	return webrtc.NewAPI(webrtc.WithMediaEngine(engine)).NewPeerConnection(webrtc.Configuration{})
}

func setAuth(req *http.Request, config Config) {
	req.SetBasicAuth(config.Username, config.Password)
}

func exchangeSDP(ctx context.Context, config Config, method, endpoint string, offer webrtc.SessionDescription) (webrtc.SessionDescription, string, error) {
	if err := config.Validate(); err != nil {
		return webrtc.SessionDescription{}, "", err
	}
	requestCtx, cancel := context.WithTimeout(ctx, config.timeout())
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, method, endpoint, strings.NewReader(offer.SDP))
	if err != nil {
		return webrtc.SessionDescription{}, "", err
	}
	req.Header.Set("Content-Type", "application/sdp")
	setAuth(req, config)
	resp, err := newHTTPClient().Do(req)
	if err != nil {
		return webrtc.SessionDescription{}, "", fmt.Errorf("MediaMTX %s negotiation failed: %w", method, err)
	}
	defer resp.Body.Close()
	location := ""
	if loc := resp.Header.Get("Location"); loc != "" {
		resolved, e := req.URL.Parse(loc)
		if e != nil || resolved.Host != req.URL.Host || resolved.Scheme != req.URL.Scheme {
			return webrtc.SessionDescription{}, "", errors.New("MediaMTX returned an unsafe session URL")
		}
		location = resolved.String()
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSDPBytes+1))
	if err != nil || len(body) > maxSDPBytes {
		return webrtc.SessionDescription{}, location, errors.New("MediaMTX returned an invalid or oversized SDP response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return webrtc.SessionDescription{}, "", &HTTPStatusError{Method: method, Code: resp.StatusCode}
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "application/sdp") {
		return webrtc.SessionDescription{}, location, errors.New("MediaMTX response is not SDP")
	}
	return webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: string(body)}, location, nil
}

func deleteResource(ctx context.Context, config Config, location string) error {
	if location == "" {
		return nil
	}
	requestCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodDelete, location, nil)
	if err != nil {
		return err
	}
	setAuth(req, config)
	resp, err := newHTTPClient().Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		// MediaMTX may have already removed a WHIP/WHEP resource after its
		// peer disconnected. Treat DELETE as idempotent when it is absent.
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("MediaMTX rejected session DELETE with HTTP %d", resp.StatusCode)
	}
	return nil
}

func cleanupFailedNegotiation(config Config, location string, pc *webrtc.PeerConnection, cause error) error {
	if err := deleteResource(context.Background(), config, location); err != nil {
		cause = errors.Join(cause, fmt.Errorf("delete failed MediaMTX session: %w", err))
	}
	if pc != nil {
		if err := pc.Close(); err != nil {
			cause = errors.Join(cause, fmt.Errorf("close failed WebRTC peer connection: %w", err))
		}
	}
	return cause
}

type publisher struct {
	config  Config
	pc      *webrtc.PeerConnection
	track   *webrtc.TrackLocalStaticSample
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	failure chan error
	mu      sync.Mutex
	stats   Stats
	delete  string
	close   sync.Once
}

func newPublisher(ctx context.Context, config Config) (*publisher, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	pc, err := newPeerConnection()
	if err != nil {
		return nil, err
	}
	track, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: CodecClockRate, Channels: 1}, "talkback", "lab")
	if err != nil {
		_ = pc.Close()
		return nil, err
	}
	if _, err = pc.AddTrack(track); err != nil {
		_ = pc.Close()
		return nil, err
	}
	offer, err := pc.CreateOffer(nil)
	if err == nil {
		err = pc.SetLocalDescription(offer)
	}
	if err != nil {
		_ = pc.Close()
		return nil, err
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	select {
	case <-gathered:
	case <-ctx.Done():
		_ = pc.Close()
		return nil, ctx.Err()
	case <-time.After(config.timeout()):
		_ = pc.Close()
		return nil, errors.New("talker ICE gathering timed out")
	}
	answer, location, err := exchangeSDP(ctx, config, http.MethodPost, config.endpoint("whip"), *pc.LocalDescription())
	if err != nil {
		_ = pc.Close()
		return nil, err
	}
	if err = pc.SetRemoteDescription(answer); err != nil {
		return nil, cleanupFailedNegotiation(config, location, pc, fmt.Errorf("apply WHIP answer: %w", err))
	}
	connected := make(chan struct{}, 1)
	failure := make(chan error, 1)
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateConnected {
			select {
			case connected <- struct{}{}:
			default:
			}
		}
		if state == webrtc.PeerConnectionStateFailed {
			select {
			case failure <- errors.New("WHIP publisher connection failed"):
			default:
			}
		}
	})
	if pc.ConnectionState() == webrtc.PeerConnectionStateConnected {
		connected <- struct{}{}
	}
	waitCtx, cancel := context.WithTimeout(ctx, config.timeout())
	defer cancel()
	select {
	case <-connected:
	case <-waitCtx.Done():
		return nil, cleanupFailedNegotiation(config, location, pc, errors.New("talker WebRTC connection did not become connected"))
	}
	// The publisher lifetime is owned by the returned session, not the
	// short-lived signaling request that created it.
	streamCtx, streamCancel := context.WithCancel(context.Background())
	p := &publisher{config: config, pc: pc, track: track, ctx: streamCtx, cancel: streamCancel, done: make(chan struct{}), failure: failure, delete: location}
	p.stats = Stats{CameraID: config.CameraID, Path: config.Path, Codec: CodecPCMU, SampleRate: CodecClockRate, Channels: 1}
	go p.runTone()
	return p, nil
}

func (p *publisher) runTone() {
	defer close(p.done)
	ticker := time.NewTicker(packetDuration)
	defer ticker.Stop()
	var offset uint64
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-ticker.C:
			payload := EncodeTonePCMU(440, 7000, offset)
			if err := p.track.WriteSample(media.Sample{Data: payload, Duration: packetDuration}); err != nil {
				select {
				case p.failure <- errors.New("WHIP audio write failed"):
				default:
				}
				return
			}
			offset += uint64(len(payload))
			p.mu.Lock()
			p.stats.PublisherPackets++
			p.stats.PublisherBytes += uint64(len(payload))
			p.mu.Unlock()
		}
	}
}

func (p *publisher) snapshot() Stats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

func (p *publisher) stop(ctx context.Context) error {
	var result error
	p.close.Do(func() {
		p.cancel()
		select {
		case <-p.done:
		case <-time.After(2 * time.Second):
			result = errors.New("talker audio producer did not stop")
		}
		if err := deleteResource(ctx, p.config, p.delete); err != nil && result == nil {
			result = err
		}
		if err := p.pc.Close(); err != nil && result == nil {
			result = err
		}
	})
	return result
}

type receiver struct {
	config       Config
	pc           *webrtc.PeerConnection
	sink         SpeakerSink
	ctx          context.Context
	cancel       context.CancelFunc
	mu           sync.Mutex
	stats        Stats
	delete       string
	packets      chan struct{}
	done         chan struct{}
	started      chan struct{}
	startOnce    sync.Once
	close        sync.Once
	trackErr     chan error
	lastPacketAt atomic.Int64
}

func newReceiver(ctx context.Context, config Config, sink SpeakerSink) (*receiver, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	config = config.reader()
	if sink == nil {
		return nil, errors.New("speaker sink is required")
	}
	pc, err := newPeerConnection()
	if err != nil {
		return nil, err
	}
	if _, err = pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		_ = pc.Close()
		return nil, err
	}
	// Reader shutdown is explicit through receiver.stop; the setup context
	// must not own an established media session.
	rctx, cancel := context.WithCancel(context.Background())
	r := &receiver{config: config, pc: pc, sink: sink, ctx: rctx, cancel: cancel, packets: make(chan struct{}, 1), done: make(chan struct{}), started: make(chan struct{}), trackErr: make(chan error, 1)}
	r.stats = Stats{CameraID: config.CameraID, Path: config.Path, Codec: CodecPCMU, SampleRate: CodecClockRate, Channels: 1}
	pc.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		r.startOnce.Do(func() {
			close(r.started)
			go r.readTrack(track)
		})
	})
	offer, err := pc.CreateOffer(nil)
	if err == nil {
		err = pc.SetLocalDescription(offer)
	}
	if err != nil {
		cancel()
		_ = pc.Close()
		return nil, err
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	select {
	case <-gathered:
	case <-ctx.Done():
		cancel()
		_ = pc.Close()
		return nil, ctx.Err()
	case <-time.After(config.timeout()):
		cancel()
		_ = pc.Close()
		return nil, errors.New("receiver ICE gathering timed out")
	}
	answer, location, err := exchangeSDP(ctx, config, http.MethodPost, config.endpoint("whep"), *pc.LocalDescription())
	if err != nil {
		cancel()
		_ = pc.Close()
		return nil, err
	}
	r.delete = location
	if err = pc.SetRemoteDescription(answer); err != nil {
		cancel()
		return nil, cleanupFailedNegotiation(config, location, pc, fmt.Errorf("apply WHEP answer: %w", err))
	}
	connected := make(chan struct{}, 1)
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateConnected {
			select {
			case connected <- struct{}{}:
			default:
			}
		}
		if state == webrtc.PeerConnectionStateFailed {
			select {
			case r.trackErr <- errors.New("WHEP connection failed"):
			default:
			}
		}
	})
	if pc.ConnectionState() == webrtc.PeerConnectionStateConnected {
		connected <- struct{}{}
	}
	waitCtx, waitCancel := context.WithTimeout(ctx, config.timeout())
	defer waitCancel()
	select {
	case <-connected:
	case trackErr := <-r.trackErr:
		cancel()
		return nil, cleanupFailedNegotiation(config, location, pc, fmt.Errorf("receiver WebRTC connection failed: %w", trackErr))
	case <-waitCtx.Done():
		cancel()
		return nil, cleanupFailedNegotiation(config, location, pc, errors.New("receiver WebRTC connection did not become connected"))
	}
	return r, nil
}

func (r *receiver) readTrack(track *webrtc.TrackRemote) {
	defer close(r.done)
	codec := track.Codec()
	// RTP's static PCMU payload type is mono; SDP may omit the optional channel
	// count, which Pion reports as zero. Explicit values must still be mono.
	if !strings.EqualFold(codec.MimeType, CodecPCMU) || codec.ClockRate != CodecClockRate || (codec.Channels != 0 && codec.Channels != 1) {
		select {
		case r.trackErr <- fmt.Errorf("receiver negotiated unexpected audio codec %q/%dHz/%dch fmtp=%q", codec.MimeType, codec.ClockRate, codec.Channels, codec.SDPFmtpLine):
		default:
		}
		return
	}
	r.mu.Lock()
	r.stats.Codec = codec.MimeType
	r.stats.SampleRate = int(codec.ClockRate)
	r.mu.Unlock()
	var lastSequence uint16
	var lastTimestamp uint32
	hasPacket := false
	for {
		packet, _, err := track.ReadRTP()
		if err != nil || r.ctx.Err() != nil {
			if r.ctx.Err() == nil {
				select {
				case r.trackErr <- errors.New("WHEP audio track ended unexpectedly"):
				default:
				}
			}
			return
		}
		if packet == nil || len(packet.Payload) != 160 {
			r.mu.Lock()
			r.stats.MalformedPackets++
			r.mu.Unlock()
			continue
		}
		if hasPacket {
			sequenceDelta := uint16(packet.SequenceNumber - lastSequence)
			if sequenceDelta == 0 {
				r.mu.Lock()
				r.stats.MalformedPackets++
				r.mu.Unlock()
				continue
			}
			if sequenceDelta > 1 {
				r.mu.Lock()
				r.stats.SequenceLoss += uint64(sequenceDelta - 1)
				r.mu.Unlock()
			}
			timestampDelta := packet.Timestamp - lastTimestamp
			if timestampDelta == 0 || timestampDelta >= 1<<31 {
				r.mu.Lock()
				r.stats.MalformedPackets++
				r.mu.Unlock()
				continue
			}
		}
		lastSequence, lastTimestamp, hasPacket = packet.SequenceNumber, packet.Timestamp, true
		r.lastPacketAt.Store(time.Now().UnixNano())
		pcm := DecodePCMU(packet.Payload)
		if err := r.sink.WritePCM(pcm); err != nil {
			select {
			case r.trackErr <- fmt.Errorf("speaker sink rejected audio: %w", err):
			default:
			}
			return
		}
		r.mu.Lock()
		r.stats.ReceiverPackets++
		r.stats.ReceiverBytes += uint64(len(packet.Payload))
		r.mu.Unlock()
		select {
		case r.packets <- struct{}{}:
		default:
		}
	}
}

func (r *receiver) waitPackets(ctx context.Context, count uint64) error {
	for {
		r.mu.Lock()
		received := r.stats.ReceiverPackets
		r.mu.Unlock()
		if received >= count {
			return nil
		}
		select {
		case <-r.packets:
		case err := <-r.trackErr:
			return err
		case <-r.ctx.Done():
			return errors.New("receiver stopped before audio arrived")
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (r *receiver) snapshot() Stats {
	r.mu.Lock()
	result := r.stats
	r.mu.Unlock()
	result.Speaker = r.sink.Snapshot()
	return result
}

func (r *receiver) stop(ctx context.Context) error {
	var result error
	r.close.Do(func() {
		r.cancel()
		if err := deleteResource(ctx, r.config, r.delete); err != nil {
			result = err
		}
		if err := r.pc.Close(); err != nil && result == nil {
			result = err
		}
		select {
		case <-r.done:
		case <-r.started:
			select {
			case <-r.done:
			case <-time.After(2 * time.Second):
				if result == nil {
					result = errors.New("WHEP RTP reader did not stop")
				}
			}
		default:
		}
	})
	return result
}

// ValidatePacketSequence is exposed for deterministic unit tests and diagnostics.
func ValidatePacketSequence(previous, current *rtp.Packet) (uint64, error) {
	if previous == nil || current == nil || len(current.Payload) == 0 {
		return 0, errors.New("invalid RTP packet")
	}
	delta := uint16(current.SequenceNumber - previous.SequenceNumber)
	if delta == 0 || current.Timestamp == previous.Timestamp {
		return 0, errors.New("duplicate or non-advancing RTP packet")
	}
	return uint64(delta - 1), nil
}
