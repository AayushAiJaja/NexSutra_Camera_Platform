package cameralink

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

type AgentConfig struct {
	CameraID                 string
	Token                    string
	SignalingURL             string
	Environment              string
	AllowInsecureDevelopment bool
	ReconnectInterval        time.Duration
	ICEURLs                  []string
	VideoSource              string
	VideoCodec               string
	AudioSource              string
	VideoFile                string
	OutputWidth              int
	OutputHeight             int
	OutputFPS                int
	MockSDKProfile           string
	MockSDKFault             string
}

type Agent struct {
	config             AgentConfig
	runner             mediaRunner
	videoFormat        videoFormat
	videoSourceFactory videoSourceFactory
	audioRunner        audioSourceRunner
	deviceSDK          cameraSDKLifecycle
	activeMu           sync.RWMutex
	activePC           *webrtc.PeerConnection
	activeMedia        *mediaController
	activeCtx          context.Context
}

func NewAgent(config AgentConfig) (*Agent, error) {
	if strings.TrimSpace(config.CameraID) == "" || strings.TrimSpace(config.Token) == "" {
		return nil, errors.New("camera ID and auth token are required")
	}
	u, err := url.Parse(config.SignalingURL)
	if err != nil || (u.Scheme != "ws" && u.Scheme != "wss") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("SIGNALING_URL must be an absolute ws(s) URL without credentials/query/fragment")
	}
	if u.Scheme != "wss" && !(config.Environment == "development" && config.AllowInsecureDevelopment) {
		return nil, errors.New("plain WS camera signaling is allowed only with explicit development configuration")
	}
	if config.Environment != "development" && config.AllowInsecureDevelopment {
		return nil, errors.New("insecure camera signaling cannot be enabled outside development")
	}
	if config.ReconnectInterval <= 0 {
		config.ReconnectInterval = 3 * time.Second
	}
	if config.VideoSource == "" {
		config.VideoSource = "synthetic"
	}
	if config.AudioSource == "" {
		config.AudioSource = "tone"
	}
	if config.VideoSource == "test" {
		config.VideoSource = "synthetic"
	}
	if config.VideoCodec == "" {
		config.VideoCodec = string(videoCodecVP8)
	}
	codec := videoCodec(strings.ToLower(strings.TrimSpace(config.VideoCodec)))
	if codec != videoCodecVP8 && codec != videoCodecH264 {
		return nil, errors.New("CAMERA_VIDEO_CODEC must be vp8 or h264")
	}
	if codec == videoCodecH264 && config.Environment != "development" {
		return nil, errors.New("experimental H.264 is available only in development")
	}
	if config.AudioSource != "tone" {
		return nil, errors.New("synthetic audio source must be tone")
	}
	if config.OutputWidth == 0 {
		config.OutputWidth = 640
	}
	if config.OutputHeight == 0 {
		config.OutputHeight = 360
	}
	if config.OutputFPS == 0 {
		config.OutputFPS = 15
	}
	if config.OutputWidth < 16 || config.OutputWidth > 1920 || config.OutputWidth%2 != 0 || config.OutputHeight < 16 || config.OutputHeight > 1080 || config.OutputHeight%2 != 0 || config.OutputFPS < 1 || config.OutputFPS > 30 {
		return nil, errors.New("virtual camera output must be within 16x16..1920x1080 and 1..30 fps")
	}
	var runner mediaRunner
	videoFormat := videoFormat{Codec: videoCodecVP8, Profile: "0", ClockRate: 90000, Width: config.OutputWidth, Height: config.OutputHeight, NominalDuration: time.Second / time.Duration(config.OutputFPS)}
	var sourceFactory videoSourceFactory
	var audioRunner audioSourceRunner
	var deviceSDK cameraSDKLifecycle
	switch config.VideoSource {
	case "synthetic":
		if codec == videoCodecH264 {
			sourceFactory = func() encodedVideoSource {
				return newSyntheticH264Source(config.OutputWidth, config.OutputHeight, config.OutputFPS, exec.CommandContext)
			}
		} else {
			runner = runTestMedia
			sourceFactory = func() encodedVideoSource {
				return newSyntheticVP8Source(config.OutputWidth, config.OutputHeight, config.OutputFPS, exec.CommandContext)
			}
		}
		videoFormat = sourceFactory().Format()
		audioRunner = func(ctx context.Context, audio *webrtc.TrackLocalStaticSample) error {
			audioTone(ctx, audio)
			return nil
		}
	case "mock-sdk":
		if codec != videoCodecH264 {
			return nil, errors.New("mock SDK source requires the development-only H.264 opt-in")
		}
		sdk, err := newMockCameraSDK(config.MockSDKProfile, config.MockSDKFault, newMockSDKMediaFactory(config.OutputWidth, config.OutputHeight, config.OutputFPS, exec.CommandContext))
		if err != nil {
			return nil, err
		}
		deviceSDK = sdk
		videoFormat = sdk.VideoFormat(config.OutputWidth, config.OutputHeight, config.OutputFPS)
		sourceFactory = func() encodedVideoSource { return newMockSDKVideoSource(sdk, videoFormat) }
		audioRunner = func(ctx context.Context, audio *webrtc.TrackLocalStaticSample) error {
			audioTone(ctx, audio)
			return nil
		}
	case "file":
		if codec != videoCodecVP8 {
			return nil, errors.New("H.264 is supported only by the synthetic experiment source")
		}
		if strings.TrimSpace(config.VideoFile) == "" {
			return nil, errors.New("VIRTUAL_CAMERA_VIDEO_FILE is required when VIRTUAL_CAMERA_MEDIA_SOURCE=file")
		}
		runner = func(ctx context.Context, video, audio *webrtc.TrackLocalStaticSample, ready func(error)) error {
			return runFileMedia(ctx, video, audio, ready, config.VideoFile, config.OutputWidth, config.OutputHeight, config.OutputFPS)
		}
	default:
		return nil, errors.New("camera video source must be synthetic, file, or mock-sdk")
	}
	if err := videoFormat.validate(); err != nil {
		return nil, err
	}
	return &Agent{config: config, runner: runner, videoFormat: videoFormat, videoSourceFactory: sourceFactory, audioRunner: audioRunner, deviceSDK: deviceSDK}, nil
}

func (a *Agent) Run(ctx context.Context) (runErr error) {
	if a.deviceSDK != nil {
		if err := a.deviceSDK.Initialize(ctx); err != nil {
			return err
		}
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), mediaStopTimeout)
			defer cancel()
			if err := a.deviceSDK.Shutdown(shutdownCtx); err != nil {
				runErr = errors.Join(runErr, errors.New("camera SDK shutdown failed"))
			}
		}()
	}
	for ctx.Err() == nil {
		if err := a.runSession(ctx); ctx.Err() != nil {
			break
		} else if err != nil {
			fmt.Printf("camera session ended: %s\n", sanitizeAgentError(err))
		}
		timer := time.NewTimer(a.config.ReconnectInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return ctx.Err()
}

func (a *Agent) runSession(ctx context.Context) error {
	sessionCtx, cancelSession := context.WithCancel(ctx)
	defer cancelSession()
	config := webrtc.Configuration{}
	if len(a.config.ICEURLs) > 0 {
		config.ICEServers = []webrtc.ICEServer{{URLs: a.config.ICEURLs}}
	}
	pc, err := newPeerConnectionForVideoFormat(config, a.videoFormat)
	if err != nil {
		return err
	}
	defer pc.Close()
	dc, err := pc.CreateDataChannel("control-v1", &webrtc.DataChannelInit{Ordered: ptr(true)})
	if err != nil {
		return err
	}
	commands := make(chan Message, 8)
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		if len(msg.Data) > maxMessageBytes {
			_ = dc.Close()
			return
		}
		var m Message
		if json.Unmarshal(msg.Data, &m) != nil || m.Validate(maxMessageBytes) != nil || m.CameraID != a.config.CameraID || m.Type != TypeCommand {
			_ = dc.Close()
			return
		}
		select {
		case commands <- m:
		default:
			_ = dc.Close()
		}
	})
	dcClosed := make(chan struct{})
	var dcClosedOnce sync.Once
	dc.OnClose(func() { dcClosedOnce.Do(func() { close(dcClosed) }) })
	if err := a.videoFormat.validate(); err != nil {
		return err
	}
	videoCapability := webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: a.videoFormat.ClockRate}
	if a.videoFormat.Codec == videoCodecH264 {
		videoCapability = webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: a.videoFormat.ClockRate, SDPFmtpLine: a.videoFormat.SDPFmtpLine}
	}
	video, err := webrtc.NewTrackLocalStaticSample(videoCapability, "video", "camera")
	if err != nil {
		return err
	}
	audio, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: 8000, Channels: 1}, "audio", "camera")
	if err != nil {
		return err
	}
	if _, err = pc.AddTrack(video); err != nil {
		return err
	}
	if _, err = pc.AddTrack(audio); err != nil {
		return err
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		return err
	}
	if err = pc.SetLocalDescription(offer); err != nil {
		return err
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	select {
	case <-gathered:
	case <-time.After(15 * time.Second):
		return errors.New("ICE gathering timed out")
	case <-ctx.Done():
		return ctx.Err()
	}
	u, _ := url.Parse(a.config.SignalingURL)
	q := u.Query()
	q.Set("camera_id", a.config.CameraID)
	u.RawQuery = q.Encode()
	conn, _, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{HTTPHeader: map[string][]string{"Authorization": {"Bearer " + a.config.Token}}})
	if err != nil {
		return err
	}
	defer conn.Close(websocket.StatusNormalClosure, "camera session ended")
	if err = conn.Write(ctx, websocket.MessageText, mustJSON(*pc.LocalDescription())); err != nil {
		return err
	}
	readCtx, cancel := context.WithTimeout(sessionCtx, 15*time.Second)
	defer cancel()
	_, raw, err := conn.Read(readCtx)
	if err != nil {
		return err
	}
	var answer webrtc.SessionDescription
	if json.Unmarshal(raw, &answer) != nil || answer.Type != webrtc.SDPTypeAnswer {
		return errors.New("signaling server returned invalid SDP answer")
	}
	if err = pc.SetRemoteDescription(answer); err != nil {
		return err
	}
	outbound := make(chan Message, 32)
	writerDone := make(chan struct{})
	heartbeatDone := make(chan struct{})
	readErrors := make(chan error, 1)
	readerDone := make(chan struct{})
	var openOnce sync.Once
	go func() {
		defer close(writerDone)
		for {
			select {
			case <-sessionCtx.Done():
				return
			case message := <-outbound:
				if sessionCtx.Err() != nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
					return
				}
				if dc.SendText(string(mustJSON(message))) != nil {
					cancelSession()
					return
				}
			}
		}
	}()
	defer func() {
		cancelSession()
		_ = conn.Close(websocket.StatusNormalClosure, "camera session ended")
		openOnce.Do(func() { close(heartbeatDone) })
		<-heartbeatDone
		<-writerDone
		<-readerDone
	}()
	queueMessage := func(message Message) bool {
		select {
		case outbound <- message:
			return true
		case <-sessionCtx.Done():
			return false
		}
	}
	mediaReport := func(snapshot mediaSnapshot) {
		message := Message{Version: ProtocolVersion, Type: TypeStatus, CameraID: a.config.CameraID, Payload: mustJSON(map[string]any{"streaming": snapshot.Streaming, "stream_state": snapshot.State, "stream_error": snapshot.Error})}
		queueMessage(message)
	}
	var media *mediaController
	if a.videoSourceFactory != nil {
		media = newMediaControllerWithVideoSource(a.videoSourceFactory, a.audioRunner, video, audio, mediaReport)
	} else {
		media = newMediaController(a.runner, video, audio, mediaReport)
	}
	a.activeMu.Lock()
	a.activePC, a.activeMedia, a.activeCtx = pc, media, sessionCtx
	a.activeMu.Unlock()
	defer func() {
		cancelSession()
		a.activeMu.Lock()
		if a.activeMedia == media {
			a.activePC, a.activeMedia, a.activeCtx = nil, nil, nil
		}
		a.activeMu.Unlock()
		stopCtx, stopCancel := context.WithTimeout(context.Background(), mediaStopTimeout)
		_ = media.Stop(stopCtx)
		stopCancel()
	}()
	dc.OnOpen(func() {
		openOnce.Do(func() {
			go func() { defer close(heartbeatDone); a.heartbeat(sessionCtx, a.config.CameraID, queueMessage) }()
		})
	})

	go func() {
		defer close(readerDone)
		for {
			if _, _, readErr := conn.Read(sessionCtx); readErr != nil {
				select {
				case readErrors <- readErr:
				case <-sessionCtx.Done():
				}
				return
			}
		}
	}()
	completed := make(map[string]Message)
	completedOrder := make([]string, 0, 128)
	for {
		select {
		case <-sessionCtx.Done():
			return sessionCtx.Err()
		case <-dcClosed:
			return errors.New("control data channel closed")
		case readErr := <-readErrors:
			return readErr
		case command := <-commands:
			if previous, ok := completed[command.RequestID]; ok {
				if previous.Command != command.Command {
					previous = commandFailure(command, "REQUEST_ID_CONFLICT", "request ID was already used")
				}
				queueMessage(previous)
				continue
			}
			response := a.executeCommand(sessionCtx, pc, media, command)
			if len(completedOrder) >= 128 {
				delete(completed, completedOrder[0])
				completedOrder = completedOrder[1:]
			}
			completedOrder = append(completedOrder, command.RequestID)
			completed[command.RequestID] = response
			if !queueMessage(response) {
				return errors.New("control data channel closed")
			}
			snapshot := media.Snapshot()
			status := Message{Version: ProtocolVersion, Type: TypeStatus, CameraID: a.config.CameraID, Payload: mustJSON(map[string]any{"streaming": snapshot.Streaming, "stream_state": snapshot.State, "stream_error": snapshot.Error})}
			queueMessage(status)
		}
	}
}

func newPeerConnectionForVideoFormat(config webrtc.Configuration, format videoFormat) (*webrtc.PeerConnection, error) {
	if format.Codec == videoCodecVP8 {
		return webrtc.NewPeerConnection(config)
	}
	if format.Codec != videoCodecH264 {
		return nil, errors.New("unsupported camera video codec")
	}
	engine, err := newH264MediaEngine(format.ClockRate, format.SDPFmtpLine)
	if err != nil {
		return nil, err
	}
	return webrtc.NewAPI(webrtc.WithMediaEngine(engine)).NewPeerConnection(config)
}

// ExecuteLocalCommand routes the connectivity protocol's command into the same
// session-owned media controller used by IF-015C. It never creates a second
// producer or a separate status owner.
func (a *Agent) ExecuteLocalCommand(ctx context.Context, command string) (json.RawMessage, error) {
	a.activeMu.RLock()
	pc, media, sessionCtx := a.activePC, a.activeMedia, a.activeCtx
	a.activeMu.RUnlock()
	if pc == nil || media == nil || sessionCtx == nil || sessionCtx.Err() != nil {
		return nil, errors.New("camera signaling session is unavailable")
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	commandCtx := ctx
	if command == CommandStartStream {
		// The start RPC is short-lived; the media producer belongs to the
		// signaling session and must survive completion of the device command.
		commandCtx = sessionCtx
	}
	msg := a.executeCommand(commandCtx, pc, media, Message{Version: ProtocolVersion, Type: TypeCommand, CameraID: a.config.CameraID, Command: command, RequestID: "local-device-command"})
	if !msg.Success {
		if msg.Error != nil {
			return msg.Payload, errors.New(msg.Error.Message)
		}
		return msg.Payload, errors.New("camera command failed")
	}
	return msg.Payload, nil
}

// LocalStatus returns a snapshot owned by the active signaling session.
func (a *Agent) LocalStatus() json.RawMessage {
	a.activeMu.RLock()
	pc, media, sessionCtx := a.activePC, a.activeMedia, a.activeCtx
	a.activeMu.RUnlock()
	if pc == nil || media == nil || sessionCtx == nil || sessionCtx.Err() != nil {
		return json.RawMessage(`{"state":"offline","streaming":false,"stream_state":"STOPPED"}`)
	}
	state := "online"
	if pc.ConnectionState() != webrtc.PeerConnectionStateConnected {
		state = "connecting"
	}
	snapshot := media.Snapshot()
	return mustJSON(map[string]any{"state": state, "streaming": snapshot.Streaming, "stream_state": snapshot.State, "stream_error": snapshot.Error})
}

func ptr(v bool) *bool { return &v }
func (a *Agent) heartbeat(ctx context.Context, cameraID string, send func(Message) bool) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			m := Message{Version: ProtocolVersion, Type: TypeHeartbeat, CameraID: cameraID, Payload: mustJSON(map[string]any{"observed_at": now.UTC()})}
			if !send(m) {
				return
			}
		}
	}
}

func (a *Agent) executeCommand(ctx context.Context, pc *webrtc.PeerConnection, media *mediaController, command Message) Message {
	payload := map[string]any{}
	success := true
	var commandErr *MessageError
	switch command.Command {
	case CommandGetStatus:
		state := "online"
		if pc.ConnectionState() != webrtc.PeerConnectionStateConnected {
			state = "connecting"
		}
		snapshot := media.Snapshot()
		payload = map[string]any{"state": state, "streaming": snapshot.Streaming, "stream_state": snapshot.State, "stream_error": snapshot.Error}
	case CommandGetCapabilities:
		payload = map[string]any{"commands": []string{CommandGetStatus, CommandGetCapabilities, CommandStartStream, CommandStopStream, CommandPing}, "video": true, "audio": true}
	case CommandPing:
		payload = map[string]any{"state": "online"}
	case CommandStartStream:
		if err := media.Start(ctx); err != nil {
			success = false
			commandErr = &MessageError{Code: "MEDIA_SOURCE_FAILED", Message: "camera media source could not be started"}
		}
		snapshot := media.Snapshot()
		payload = map[string]any{"streaming": snapshot.Streaming, "stream_state": snapshot.State, "stream_error": snapshot.Error}
	case CommandStopStream:
		stopCtx, cancel := context.WithTimeout(context.Background(), mediaStopTimeout)
		err := media.Stop(stopCtx)
		cancel()
		if err != nil {
			success = false
			commandErr = &MessageError{Code: "MEDIA_STOP_FAILED", Message: "camera media source did not stop promptly"}
		}
		snapshot := media.Snapshot()
		payload = map[string]any{"streaming": snapshot.Streaming, "stream_state": snapshot.State, "stream_error": snapshot.Error}
	}
	return Message{Version: ProtocolVersion, Type: TypeCommandResponse, RequestID: command.RequestID, CameraID: command.CameraID, Command: command.Command, Success: success, Error: commandErr, Payload: mustJSON(payload)}
}

func commandFailure(command Message, code, text string) Message {
	return Message{Version: ProtocolVersion, Type: TypeCommandResponse, RequestID: command.RequestID, CameraID: command.CameraID, Command: command.Command, Error: &MessageError{Code: code, Message: text}, Payload: json.RawMessage(`{}`)}
}

func sanitizeAgentError(err error) string {
	if err == nil {
		return "unknown error"
	}
	return "session interrupted"
}

func runTestMedia(ctx context.Context, video, audio *webrtc.TrackLocalStaticSample, ready func(error)) error {
	return runTestMediaWithCommand(ctx, video, audio, ready, exec.CommandContext)
}

type mediaCommandFactory func(context.Context, string, ...string) *exec.Cmd

func runTestMediaWithCommand(ctx context.Context, video, audio *webrtc.TrackLocalStaticSample, ready func(error), command mediaCommandFactory) error {
	factory := func() encodedVideoSource { return newSyntheticVP8Source(640, 360, 15, command) }
	runAudio := func(ctx context.Context, audio *webrtc.TrackLocalStaticSample) error {
		audioTone(ctx, audio)
		return nil
	}
	return runVideoSourceWithAudio(ctx, factory, video, audio, runAudio, ready)
}

func audioTone(ctx context.Context, audio *webrtc.TrackLocalStaticSample) {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	seq := uint64(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			b := make([]byte, 160)
			for i := range b {
				phase := 2 * 3.14159265 * 440 * float64(seq*160+uint64(i)) / 8000
				sample := int16(9000 * sin(phase))
				b[i] = linearToMuLaw(sample)
			}
			seq++
			if audio.WriteSample(media.Sample{Data: b, Duration: 20 * time.Millisecond}) != nil {
				return
			}
		}
	}
}

func sin(v float64) float64 { return math.Sin(v) }
func linearToMuLaw(sample int16) byte {
	const bias = 0x84
	sign := byte(0)
	x := int(sample)
	if x < 0 {
		sign = 0x80
		x = -x
	}
	if x > 32635 {
		x = 32635
	}
	x += bias
	exponent := 0
	for mask := 0x4000; exponent < 7 && x&mask == 0; mask >>= 1 {
		exponent++
	}
	mantissa := (x >> (exponent + 3)) & 0x0f
	return ^(sign | byte(exponent<<4) | byte(mantissa))
}

// Used by process entrypoint to parse integer configuration without exposing
// parser details to the protocol package.
func ParsePositiveSeconds(value string, fallback int) int {
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}
func NewRequestID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
