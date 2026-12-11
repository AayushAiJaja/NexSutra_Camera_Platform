package cameralink

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/pion/webrtc/v4"
)

const maxMessageBytes = 16 * 1024
const maxCameraSessions = 64
const publisherNegotiationTimeout = 12 * time.Second

type CameraStatus struct {
	CameraID     string    `json:"camera_id"`
	State        string    `json:"state"`
	Streaming    bool      `json:"streaming"`
	StreamState  string    `json:"stream_state,omitempty"`
	StreamError  string    `json:"stream_error,omitempty"`
	ConnectedAt  time.Time `json:"connected_at,omitempty"`
	LastSeenAt   time.Time `json:"last_seen_at,omitempty"`
	VideoPackets uint64    `json:"video_packets_received"`
	AudioPackets uint64    `json:"audio_packets_received"`
}

type publisherFactory func(context.Context, string, string) (*whipPublisher, error)

type Server struct {
	cameraTokens map[string]string
	adminToken   string
	mediaBase    string
	mediaPaths   map[string]string
	videoCodec   videoCodec
	newPublisher publisherFactory

	mu       sync.RWMutex
	sessions map[string]*session
}

type commandResult struct {
	message Message
	err     error
}

type sendRequest struct {
	ctx     context.Context
	message Message
	result  chan error
}

type pendingCommand struct {
	command string
	result  chan commandResult
}

type session struct {
	cameraID string
	pc       *webrtc.PeerConnection // immutable after the session is registered
	ctx      context.Context        // session-owned; lives until signaling disconnect/cleanup
	cancel   context.CancelFunc
	socket   *websocket.Conn     // protected by mu
	dc       *webrtc.DataChannel // protected by mu; accepted once per PeerConnection
	outbound chan sendRequest
	status   CameraStatus

	mu           sync.Mutex
	commandMu    sync.Mutex
	pending      map[string]pendingCommand
	completed    map[string]Message
	completedIDs []string
	closed       bool
	pub          *whipPublisher
	pubCreating  bool
	pubWait      chan struct{}
	pubErr       error
	pubCancel    context.CancelFunc
	pubEpoch     uint64
	pubState     string
	pubRetryAt   time.Time
}

func NewServer(cameraTokens map[string]string, adminToken, mediaBase string, mediaPaths map[string]string, publisherCredentials ...string) (*Server, error) {
	return NewServerWithVideoCodec(cameraTokens, adminToken, mediaBase, mediaPaths, string(videoCodecVP8), "production", publisherCredentials...)
}

// NewServerWithVideoCodec selects the private experiment codec for both the
// receiver validation and WHIP publisher. Existing callers stay VP8 by default.
func NewServerWithVideoCodec(cameraTokens map[string]string, adminToken, mediaBase string, mediaPaths map[string]string, codecName, environment string, publisherCredentials ...string) (*Server, error) {
	codec := videoCodec(strings.ToLower(strings.TrimSpace(codecName)))
	if codecName == "" {
		codec = videoCodecVP8
	}
	if codec != videoCodecVP8 && codec != videoCodecH264 {
		return nil, errors.New("CAMERA_VIDEO_CODEC must be vp8 or h264")
	}
	if codec == videoCodecH264 && environment != "development" {
		return nil, errors.New("experimental H.264 is available only in development")
	}
	if len(cameraTokens) == 0 || strings.TrimSpace(adminToken) == "" {
		return nil, errors.New("camera and control tokens are required")
	}
	pathOwners := make(map[string]string, len(mediaPaths))
	for id, path := range mediaPaths {
		if owner, exists := pathOwners[path]; exists && owner != id {
			return nil, errors.New("MediaMTX paths must not be shared across different cameras")
		}
		pathOwners[path] = id
	}
	for id, token := range cameraTokens {
		if strings.TrimSpace(id) == "" || strings.TrimSpace(token) == "" || mediaPaths[id] == "" {
			return nil, errors.New("every camera token requires an explicit camera media mapping")
		}
	}
	if mediaBase == "" {
		mediaBase = "http://mediamtx:8889"
	}
	factory := publisherFactory(func(ctx context.Context, base, path string) (*whipPublisher, error) {
		return newWHIPPublisherWithVideoCodec(ctx, base, path, codec)
	})
	if len(publisherCredentials) == 2 && publisherCredentials[0] != "" && publisherCredentials[1] != "" {
		user, password := publisherCredentials[0], publisherCredentials[1]
		factory = func(ctx context.Context, base, path string) (*whipPublisher, error) {
			return newWHIPPublisherWithVideoCodec(ctx, base, path, codec, user, password)
		}
	}
	return &Server{
		cameraTokens: cloneTokens(cameraTokens),
		adminToken:   adminToken,
		mediaBase:    strings.TrimRight(mediaBase, "/"),
		mediaPaths:   clonePaths(mediaPaths),
		videoCodec:   codec,
		newPublisher: factory,
		sessions:     make(map[string]*session),
	}, nil
}

func cloneTokens(input map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range input {
		out[k] = v
	}
	return out
}

func clonePaths(input map[string]string) map[string]string {
	out := make(map[string]string, len(input))
	for id, path := range input {
		out[id] = path
	}
	return out
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /v1/camera/session", s.handleCameraSession)
	mux.HandleFunc("GET /v1/cameras/{cameraId}/status", s.handleStatus)
	mux.HandleFunc("POST /v1/cameras/{cameraId}/commands", s.handleCommand)
	return mux
}

func (s *Server) authorized(r *http.Request, expected string) bool {
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	return len(got) == len(expected) && subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

func (s *Server) handleCameraSession(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("camera_id")
	if id == "" || len(id) > 128 || strings.TrimSpace(id) != id || s.cameraTokens[id] == "" || !s.authorized(r, s.cameraTokens[id]) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var pc *webrtc.PeerConnection
	var err error
	if s.videoCodec == videoCodecH264 {
		engine, engineErr := newH264MediaEngine(90000, h264SDPFmtpLine)
		if engineErr != nil {
			http.Error(w, "peer connection unavailable", http.StatusInternalServerError)
			return
		}
		pc, err = webrtc.NewAPI(webrtc.WithMediaEngine(engine)).NewPeerConnection(webrtc.Configuration{})
	} else {
		pc, err = webrtc.NewPeerConnection(webrtc.Configuration{})
	}
	if err != nil {
		http.Error(w, "peer connection unavailable", http.StatusInternalServerError)
		return
	}
	sessionCtx, sessionCancel := context.WithCancel(context.Background())
	active := &session{
		cameraID:  id,
		pc:        pc,
		ctx:       sessionCtx,
		cancel:    sessionCancel,
		outbound:  make(chan sendRequest, 128),
		status:    CameraStatus{CameraID: id, State: "signaling", StreamState: "STOPPED"},
		pending:   make(map[string]pendingCommand),
		completed: make(map[string]Message),
		pubState:  "idle",
	}
	s.mu.Lock()
	if s.sessions[id] != nil {
		s.mu.Unlock()
		sessionCancel()
		_ = pc.Close()
		http.Error(w, "camera already connected", http.StatusConflict)
		return
	}
	if len(s.sessions) >= maxCameraSessions {
		s.mu.Unlock()
		sessionCancel()
		_ = pc.Close()
		http.Error(w, "camera session limit reached", http.StatusServiceUnavailable)
		return
	}
	s.sessions[id] = active
	s.mu.Unlock()

	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		active.mu.Lock()
		if active.closed || active.dc != nil || dc.Label() != "control-v1" || !dc.Ordered() {
			active.mu.Unlock()
			_ = dc.Close()
			return
		}
		active.dc = dc
		active.mu.Unlock()
		dc.OnOpen(func() {
			if !s.isCurrent(active) {
				_ = dc.Close()
				return
			}
			active.mu.Lock()
			if active.closed || active.dc != dc {
				active.mu.Unlock()
				_ = dc.Close()
				return
			}
			active.status.State = "online"
			active.status.ConnectedAt = time.Now().UTC()
			active.status.LastSeenAt = active.status.ConnectedAt
			active.mu.Unlock()
			go s.dataChannelWriter(active, dc)
			go s.monitorHeartbeat(active)
		})
		dc.OnClose(func() { s.removeSession(active) })
		dc.OnMessage(func(data webrtc.DataChannelMessage) {
			s.handleDataChannelMessage(active, dc, data.Data)
		})
	})
	pc.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		if track.Kind() != webrtc.RTPCodecTypeVideo && track.Kind() != webrtc.RTPCodecTypeAudio {
			return
		}
		if track.Kind() == webrtc.RTPCodecTypeVideo && !s.incomingVideoCodecMatches(track.Codec()) {
			slog.Warn("camera video codec did not match the configured relay codec", "camera_id", active.cameraID, "codec", track.Codec().MimeType, "clock_rate", track.Codec().ClockRate, "fmtp", track.Codec().SDPFmtpLine)
			s.removeSession(active)
			return
		}
		if track.Kind() == webrtc.RTPCodecTypeVideo {
			codec := track.Codec()
			slog.Info("camera video codec negotiated", "camera_id", active.cameraID, "codec", codec.MimeType, "payload_type", codec.PayloadType, "clock_rate", codec.ClockRate, "fmtp", codec.SDPFmtpLine)
		}
		for {
			packet, _, readErr := track.ReadRTP()
			if readErr != nil || active.ctx.Err() != nil {
				return
			}
			active.mu.Lock()
			streaming := !active.closed && active.status.Streaming
			active.mu.Unlock()
			if !streaming || !s.isCurrent(active) {
				continue
			}
			publisher, publishErr := s.ensurePublisher(active)
			if publishErr != nil {
				continue
			}
			out := publisher.video
			if track.Kind() == webrtc.RTPCodecTypeAudio {
				out = publisher.audio
			}
			if out == nil || out.WriteRTP(packet) != nil {
				continue
			}
			active.mu.Lock()
			if !active.closed && active.pub == publisher {
				if track.Kind() == webrtc.RTPCodecTypeVideo {
					active.status.VideoPackets++
				} else {
					active.status.AudioPackets++
				}
			}
			active.mu.Unlock()
		}
	})
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateFailed || state == webrtc.PeerConnectionStateClosed {
			s.removeSession(active)
		}
	})

	if r.Header.Get("Origin") != "" {
		s.removeSession(active)
		http.Error(w, "browser signaling is not supported", http.StatusForbidden)
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.removeSession(active)
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	active.mu.Lock()
	if active.closed {
		active.mu.Unlock()
		_ = conn.Close(websocket.StatusGoingAway, "session ended")
		return
	}
	active.socket = conn
	active.mu.Unlock()

	var offer webrtc.SessionDescription
	readCtx, cancel := context.WithTimeout(active.ctx, 15*time.Second)
	_, payload, err := conn.Read(readCtx)
	cancel()
	if err != nil || len(payload) > 1<<20 || json.Unmarshal(payload, &offer) != nil || offer.Type != webrtc.SDPTypeOffer {
		s.removeSession(active)
		return
	}
	if err = pc.SetRemoteDescription(offer); err != nil {
		s.removeSession(active)
		return
	}
	answer, err := pc.CreateAnswer(nil)
	if err == nil {
		err = pc.SetLocalDescription(answer)
	}
	if err != nil {
		s.removeSession(active)
		return
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	select {
	case <-gathered:
	case <-timer.C:
		s.removeSession(active)
		return
	case <-active.ctx.Done():
		return
	}
	if err = conn.Write(active.ctx, websocket.MessageText, mustJSON(*pc.LocalDescription())); err != nil {
		s.removeSession(active)
		return
	}
	for active.ctx.Err() == nil {
		if _, _, err = conn.Read(active.ctx); err != nil {
			s.removeSession(active)
			return
		}
	}
}

func (s *Server) incomingVideoCodecMatches(codec webrtc.RTPCodecParameters) bool {
	if !strings.EqualFold(codec.MimeType, "video/"+string(s.videoCodec)) || codec.ClockRate != 90000 {
		return false
	}
	if s.videoCodec == videoCodecH264 {
		params := parseCodecParams(codec.SDPFmtpLine)
		return params["packetization-mode"] == "1" && strings.EqualFold(params["profile-level-id"], h264ProfileLevelID)
	}
	return true
}

func parseCodecParams(raw string) map[string]string {
	params := make(map[string]string)
	for _, field := range strings.Split(raw, ";") {
		key, value, found := strings.Cut(strings.TrimSpace(field), "=")
		if found {
			params[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(value)
		}
	}
	return params
}

func (s *Server) isCurrent(active *session) bool {
	s.mu.RLock()
	current := s.sessions[active.cameraID] == active
	s.mu.RUnlock()
	return current
}

func (s *Server) handleDataChannelMessage(active *session, dc *webrtc.DataChannel, data []byte) {
	if len(data) == 0 || len(data) > maxMessageBytes {
		_ = dc.Close()
		return
	}
	var message Message
	if json.Unmarshal(data, &message) != nil || message.Validate(maxMessageBytes) != nil || message.CameraID != active.cameraID {
		_ = dc.Close()
		return
	}
	if !s.isCurrent(active) {
		return
	}
	active.mu.Lock()
	if active.closed || active.dc != dc {
		active.mu.Unlock()
		return
	}
	active.status.LastSeenAt = time.Now().UTC()
	switch message.Type {
	case TypeHeartbeat:
		active.mu.Unlock()
		return
	case TypeStatus:
		var payload struct {
			Streaming   bool   `json:"streaming"`
			StreamState string `json:"stream_state"`
			StreamError string `json:"stream_error"`
		}
		if decodeStrict(message.Payload, &payload) != nil {
			active.mu.Unlock()
			_ = dc.Close()
			return
		}
		active.status.Streaming = payload.Streaming
		if payload.StreamState != "" {
			active.status.StreamState = payload.StreamState
		}
		active.status.StreamError = sanitizeStreamError(payload.StreamError)
		stop := !payload.Streaming
		active.mu.Unlock()
		if stop {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), publisherNegotiationTimeout+time.Second)
				defer cancel()
				_ = s.stopPublisher(ctx, active)
			}()
		}
		return
	case TypeCommandResponse:
		pending, ok := active.pending[message.RequestID]
		if !ok || pending.command != message.Command {
			active.mu.Unlock()
			return // unknown, duplicate, late, or mismatched responses cannot satisfy a request
		}
		if validateCommandPayload(message) != nil {
			delete(active.pending, message.RequestID)
			active.mu.Unlock()
			pending.result <- commandResult{err: errors.New("camera returned an invalid command response")}
			return
		}
		delete(active.pending, message.RequestID)
		active.completed[message.RequestID] = message
		active.completedIDs = append(active.completedIDs, message.RequestID)
		if len(active.completedIDs) > 128 {
			delete(active.completed, active.completedIDs[0])
			active.completedIDs = active.completedIDs[1:]
		}
		active.mu.Unlock()
		pending.result <- commandResult{message: message}
	default:
		active.mu.Unlock()
		_ = dc.Close()
	}
}

func validateCommandPayload(m Message) error {
	if !m.Success {
		if m.Error == nil || m.Error.Code == "" || len(m.Error.Code) > 64 || len(m.Error.Message) > 256 {
			return errors.New("invalid command error")
		}
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(m.Payload, &fields) != nil {
		return errors.New("invalid command payload")
	}
	require := func(keys ...string) error {
		for _, key := range keys {
			if _, ok := fields[key]; !ok {
				return fmt.Errorf("command payload is missing %s", key)
			}
		}
		return nil
	}
	switch m.Command {
	case CommandGetStatus:
		if err := require("state", "streaming", "stream_state"); err != nil {
			return err
		}
		var p struct {
			State       string `json:"state"`
			Streaming   bool   `json:"streaming"`
			StreamState string `json:"stream_state"`
			StreamError string `json:"stream_error"`
		}
		return decodeStrict(m.Payload, &p)
	case CommandGetCapabilities:
		if err := require("commands", "video", "audio"); err != nil {
			return err
		}
		var p struct {
			Commands []string `json:"commands"`
			Video    bool     `json:"video"`
			Audio    bool     `json:"audio"`
		}
		if err := decodeStrict(m.Payload, &p); err != nil || len(p.Commands) == 0 || len(p.Commands) > 16 {
			return errors.New("invalid camera capabilities")
		}
		for _, command := range p.Commands {
			if !validCommand(command) {
				return errors.New("invalid camera capability")
			}
		}
		return nil
	case CommandStartStream, CommandStopStream:
		if err := require("streaming", "stream_state"); err != nil {
			return err
		}
		var p struct {
			Streaming   bool   `json:"streaming"`
			StreamState string `json:"stream_state"`
			StreamError string `json:"stream_error"`
		}
		return decodeStrict(m.Payload, &p)
	case CommandPing:
		if err := require("state"); err != nil {
			return err
		}
		var p struct {
			State string `json:"state"`
		}
		return decodeStrict(m.Payload, &p)
	default:
		return errors.New("unsupported command")
	}
}

func decodeStrict(raw json.RawMessage, out any) error {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("trailing JSON")
	}
	return nil
}

func sanitizeStreamError(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	// Never relay process diagnostics; only a short fixed status is northbound.
	return "media source failed"
}

func (s *Server) dataChannelWriter(active *session, dc *webrtc.DataChannel) {
	for {
		select {
		case <-active.ctx.Done():
			return
		case request := <-active.outbound:
			if request.ctx.Err() != nil || active.ctx.Err() != nil || !s.isCurrent(active) || dc.ReadyState() != webrtc.DataChannelStateOpen {
				select {
				case request.result <- errors.New("camera session is unavailable"):
				default:
				}
				continue
			}
			err := dc.SendText(string(mustJSON(request.message)))
			select {
			case request.result <- err:
			default:
			}
			if err != nil {
				s.removeSession(active)
				return
			}
		}
	}
}

func (s *Server) monitorHeartbeat(active *session) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-active.ctx.Done():
			return
		case now := <-ticker.C:
			active.mu.Lock()
			last := active.status.LastSeenAt
			active.mu.Unlock()
			if last.IsZero() || now.Sub(last) > 20*time.Second {
				s.removeSession(active)
				return
			}
			if !s.isCurrent(active) {
				return
			}
		}
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func (s *Server) removeSession(active *session) {
	s.mu.Lock()
	if s.sessions[active.cameraID] != active {
		s.mu.Unlock()
		return
	}
	active.mu.Lock() // global session map is always acquired before session state
	delete(s.sessions, active.cameraID)
	if active.closed {
		active.mu.Unlock()
		s.mu.Unlock()
		return
	}
	active.closed = true
	active.status.State = "offline"
	active.status.Streaming = false
	active.status.StreamState = "STOPPED"
	socket := active.socket
	dc := active.dc
	pub := active.pub
	active.pub = nil
	active.pubState = "closed"
	if active.pubCancel != nil {
		active.pubCancel()
		active.pubCancel = nil
	}
	active.cancel()
	for id, pending := range active.pending {
		delete(active.pending, id)
		select {
		case pending.result <- commandResult{err: errors.New("camera disconnected")}:
		default:
		}
	}
	active.mu.Unlock()
	s.mu.Unlock()
	if socket != nil {
		_ = socket.Close(websocket.StatusGoingAway, "session ended")
	}
	if dc != nil {
		_ = dc.Close()
	}
	if pub != nil {
		pub.close()
	}
	_ = active.pc.Close()
}

// Disconnect terminates one active lab session and is used by lifecycle tests.
func (s *Server) Disconnect(cameraID string) bool {
	s.mu.RLock()
	active := s.sessions[cameraID]
	s.mu.RUnlock()
	if active == nil {
		return false
	}
	s.removeSession(active)
	return true
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r, s.adminToken) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id := r.PathValue("cameraId")
	s.mu.RLock()
	active := s.sessions[id]
	s.mu.RUnlock()
	if active == nil {
		writeJSON(w, http.StatusOK, CameraStatus{CameraID: id, State: "offline", StreamState: "STOPPED"})
		return
	}
	active.mu.Lock()
	status := active.status
	active.mu.Unlock()
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r, s.adminToken) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id := r.PathValue("cameraId")
	var request struct {
		Command   string `json:"command"`
		RequestID string `json:"request_id"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || !validCommand(request.Command) {
		http.Error(w, "invalid command", http.StatusBadRequest)
		return
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		http.Error(w, "invalid command", http.StatusBadRequest)
		return
	}
	s.mu.RLock()
	active := s.sessions[id]
	s.mu.RUnlock()
	if active == nil {
		http.Error(w, "camera offline", http.StatusServiceUnavailable)
		return
	}
	active.commandMu.Lock()
	defer active.commandMu.Unlock()
	if !s.isCurrent(active) {
		http.Error(w, "camera session is unavailable", http.StatusServiceUnavailable)
		return
	}
	if request.RequestID == "" {
		request.RequestID = fmt.Sprintf("req-%d", time.Now().UnixNano())
	}
	if !validRequestID(request.RequestID) {
		http.Error(w, "invalid request ID", http.StatusBadRequest)
		return
	}
	active.mu.Lock()
	dc := active.dc
	closed := active.closed
	if previous, exists := active.completed[request.RequestID]; request.RequestID != "" && exists {
		active.mu.Unlock()
		if previous.Command != request.Command {
			http.Error(w, "request ID already used for another command", http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, previous)
		return
	}
	active.mu.Unlock()
	if closed || dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		http.Error(w, "camera offline", http.StatusServiceUnavailable)
		return
	}
	response := make(chan commandResult, 1)
	active.mu.Lock()
	if active.closed || len(active.pending) >= 128 {
		active.mu.Unlock()
		http.Error(w, "camera session is unavailable", http.StatusServiceUnavailable)
		return
	}
	if _, exists := active.pending[request.RequestID]; exists {
		active.mu.Unlock()
		http.Error(w, "duplicate request ID", http.StatusConflict)
		return
	}
	active.pending[request.RequestID] = pendingCommand{command: request.Command, result: response}
	active.mu.Unlock()
	defer func() { active.mu.Lock(); delete(active.pending, request.RequestID); active.mu.Unlock() }()

	message := Message{Version: ProtocolVersion, Type: TypeCommand, RequestID: request.RequestID, CameraID: id, Command: request.Command, Payload: json.RawMessage(`{}`)}
	sent := make(chan error, 1)
	select {
	case active.outbound <- sendRequest{ctx: r.Context(), message: message, result: sent}:
	case <-active.ctx.Done():
		http.Error(w, "camera offline", http.StatusServiceUnavailable)
		return
	case <-r.Context().Done():
		return
	}
	select {
	case err := <-sent:
		if err != nil {
			http.Error(w, "command send failed", http.StatusServiceUnavailable)
			return
		}
	case <-active.ctx.Done():
		http.Error(w, "camera disconnected", http.StatusServiceUnavailable)
		return
	case <-r.Context().Done():
		return
	}
	result, waitErr := waitCommandResponse(r.Context(), active.ctx, response, 8*time.Second)
	if waitErr != nil {
		if errors.Is(waitErr, context.DeadlineExceeded) {
			http.Error(w, "camera command timed out", http.StatusGatewayTimeout)
		} else {
			http.Error(w, "camera disconnected", http.StatusServiceUnavailable)
		}
		return
	}
	if result.err != nil {
		http.Error(w, "camera command failed", http.StatusBadGateway)
		return
	}
	if request.Command == CommandStopStream {
		stopCtx, cancel := context.WithTimeout(context.Background(), publisherNegotiationTimeout+time.Second)
		_ = s.stopPublisher(stopCtx, active)
		cancel()
	}
	writeJSON(w, http.StatusOK, result.message)
}

func waitCommandResponse(requestCtx, sessionCtx context.Context, response <-chan commandResult, timeout time.Duration) (commandResult, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case result := <-response:
		return result, nil
	case <-timer.C:
		return commandResult{}, context.DeadlineExceeded
	case <-requestCtx.Done():
		return commandResult{}, requestCtx.Err()
	case <-sessionCtx.Done():
		return commandResult{}, errors.New("camera session ended")
	}
}

func (s *Server) ensurePublisher(active *session) (*whipPublisher, error) {
	for {
		s.mu.RLock()
		active.mu.Lock()
		if s.sessions[active.cameraID] != active || active.closed || !active.status.Streaming {
			active.mu.Unlock()
			s.mu.RUnlock()
			return nil, errors.New("camera session is not streaming")
		}
		if active.pub != nil {
			pub := active.pub
			active.mu.Unlock()
			s.mu.RUnlock()
			return pub, nil
		}
		if time.Now().Before(active.pubRetryAt) {
			err := active.pubErr
			active.mu.Unlock()
			s.mu.RUnlock()
			if err == nil {
				err = errors.New("media publisher retry is delayed")
			}
			return nil, err
		}
		if active.pubCreating {
			wait := active.pubWait
			active.mu.Unlock()
			s.mu.RUnlock()
			select {
			case <-wait:
				continue
			case <-active.ctx.Done():
				return nil, active.ctx.Err()
			}
		}
		active.pubCreating = true
		active.pubState = "creating"
		active.pubEpoch++
		epoch := active.pubEpoch
		active.pubWait = make(chan struct{})
		wait := active.pubWait
		attemptCtx, attemptCancel := context.WithTimeout(active.ctx, publisherNegotiationTimeout)
		active.pubCancel = attemptCancel
		active.mu.Unlock()
		s.mu.RUnlock()

		path := s.mediaPaths[active.cameraID]
		var publisher *whipPublisher
		var err error
		if path == "" {
			err = errors.New("camera has no configured media path")
		} else {
			publisher, err = s.newPublisher(attemptCtx, s.mediaBase, path)
		}
		attemptCancel()

		s.mu.RLock()
		active.mu.Lock()
		install := s.sessions[active.cameraID] == active && !active.closed && active.status.Streaming && active.pubEpoch == epoch && err == nil
		if install {
			active.pub = publisher
			active.pubState = "active"
			active.pubRetryAt = time.Time{}
		} else {
			active.pubState = "idle"
		}
		active.pubErr = err
		if err != nil {
			active.pubRetryAt = time.Now().Add(time.Second)
		}
		active.pubCreating = false
		active.pubCancel = nil
		close(wait)
		active.mu.Unlock()
		s.mu.RUnlock()
		if publisher != nil && !install {
			publisher.close()
		}
		if !install {
			if err != nil {
				return nil, err
			}
			return nil, errors.New("camera stream stopped during publisher creation")
		}
		return publisher, nil
	}
}

func (s *Server) stopPublisher(ctx context.Context, active *session) error {
	active.mu.Lock()
	active.status.Streaming = false
	active.pubEpoch++
	active.pubRetryAt = time.Time{}
	attemptCancel := active.pubCancel
	wait := active.pubWait
	creating := active.pubCreating
	pub := active.pub
	active.pub = nil
	active.pubState = "stopping"
	active.mu.Unlock()
	if attemptCancel != nil {
		attemptCancel()
	}
	if creating {
		select {
		case <-wait:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if pub != nil {
		pub.close()
	}
	active.mu.Lock()
	if active.closed {
		active.pubState = "closed"
	} else {
		active.pubState = "idle"
	}
	active.mu.Unlock()
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
