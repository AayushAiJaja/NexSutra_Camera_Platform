package cameraconnectivity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type CommandHandler func(context.Context, string, string, string) (json.RawMessage, error)
type StatusProvider func() json.RawMessage

// ErrDeviceCredentialRejected marks an authoritative credential denial. The
// process supervisor must stop sibling signaling/media clients on this error
// so revoking the enrollment credential also ends active publication.
var ErrDeviceCredentialRejected = errors.New("camera device credential rejected")

type AgentConfig struct {
	DeviceID                 string
	CameraID                 string
	EnrollmentCredential     string
	ServerBaseURL            string
	Environment              string
	AllowInsecureDevelopment bool
	HeartbeatInterval        time.Duration
	ReconnectMin             time.Duration
	ReconnectMax             time.Duration
	CommandTimeout           time.Duration
}

type Agent struct {
	config  AgentConfig
	handler CommandHandler
	status  StatusProvider
	http    *http.Client
}

func NewAgent(config AgentConfig, handler CommandHandler, status StatusProvider) (*Agent, error) {
	if !safeIdentifier(config.DeviceID) || !safeIdentifier(config.CameraID) || len(config.EnrollmentCredential) < 24 || handler == nil || status == nil {
		return nil, errors.New("camera device identity, enrollment credential, and handlers are required")
	}
	u, err := url.Parse(strings.TrimSpace(config.ServerBaseURL))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("camera connectivity URL must be an absolute HTTP(S) URL without credentials")
	}
	if u.Scheme != "https" && !(config.Environment == "development" && config.AllowInsecureDevelopment) {
		return nil, errors.New("plain HTTP/WS camera connectivity is allowed only with explicit development configuration")
	}
	if config.Environment != "development" && config.AllowInsecureDevelopment {
		return nil, errors.New("insecure camera connectivity cannot be enabled outside development")
	}
	if config.HeartbeatInterval <= 0 {
		config.HeartbeatInterval = 10 * time.Second
	}
	if config.ReconnectMin <= 0 {
		config.ReconnectMin = time.Second
	}
	if config.ReconnectMax <= 0 {
		config.ReconnectMax = 30 * time.Second
	}
	if config.ReconnectMax < config.ReconnectMin {
		return nil, errors.New("camera reconnect maximum must be at least its minimum")
	}
	if config.CommandTimeout <= 0 {
		config.CommandTimeout = 8 * time.Second
	}
	return &Agent{config: config, handler: handler, status: status, http: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (a *Agent) Run(ctx context.Context) error {
	backoff := a.config.ReconnectMin
	for ctx.Err() == nil {
		err := a.runConnection(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrDeviceCredentialRejected) {
			return err
		}
		wait := backoff
		jitter := time.Duration(rand.Int64N(int64(maxDuration(backoff/4, time.Millisecond))))
		wait = wait - backoff/8 + jitter
		if wait > a.config.ReconnectMax {
			wait = a.config.ReconnectMax
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		backoff *= 2
		if backoff > a.config.ReconnectMax {
			backoff = a.config.ReconnectMax
		}
	}
	return ctx.Err()
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}

func (a *Agent) runConnection(parent context.Context) error {
	base, _ := url.Parse(a.config.ServerBaseURL)
	enrollURL := *base
	enrollURL.Path = strings.TrimRight(enrollURL.Path, "/") + "/device/v1/enroll"
	body, _ := json.Marshal(map[string]string{"device_id": a.config.DeviceID, "enrollment_credential": a.config.EnrollmentCredential})
	reqCtx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, enrollURL.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return fmt.Errorf("%w: enrollment was denied", ErrDeviceCredentialRejected)
		}
		return fmt.Errorf("camera enrollment rejected with status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if err != nil || len(raw) > 4096 {
		return errors.New("camera enrollment response exceeds the size limit")
	}
	var ticket struct {
		DeviceID  string    `json:"device_id"`
		CameraID  string    `json:"camera_id"`
		Token     string    `json:"connection_token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&ticket) != nil || ticket.DeviceID != a.config.DeviceID || ticket.CameraID != a.config.CameraID || ticket.Token == "" || len(ticket.Token) > 512 || time.Now().After(ticket.ExpiresAt) {
		return errors.New("invalid camera connection ticket")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return errors.New("invalid camera connection ticket")
	}
	connectURL := *base
	if connectURL.Scheme == "https" {
		connectURL.Scheme = "wss"
	} else {
		connectURL.Scheme = "ws"
	}
	connectURL.Path = strings.TrimRight(connectURL.Path, "/") + "/device/v1/connect"
	q := connectURL.Query()
	q.Set("device_id", a.config.DeviceID)
	connectURL.RawQuery = q.Encode()
	connectCtx, cancelConnect := context.WithTimeout(parent, 8*time.Second)
	conn, _, err := websocket.Dial(connectCtx, connectURL.String(), &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + ticket.Token}}})
	cancelConnect()
	if err != nil {
		return err
	}
	defer conn.Close(websocket.StatusNormalClosure, "device reconnect")
	ctx, cancelSession := context.WithCancel(parent)
	defer cancelSession()
	commands := make(chan Envelope, 16)
	readErr := make(chan error, 1)
	conn.SetReadLimit(MaxMessageBytes)
	go func() {
		for {
			_, raw, readError := conn.Read(ctx)
			if readError != nil {
				select {
				case readErr <- readError:
				default:
				}
				return
			}
			message, decodeErr := DecodeEnvelope(raw)
			if decodeErr != nil || message.DeviceID != a.config.DeviceID || message.CameraID != a.config.CameraID || (message.Type != TypeCommand && message.Type != TypeHeartbeatAck) {
				select {
				case readErr <- errors.New("invalid command envelope"):
				default:
				}
				_ = conn.Close(websocket.StatusPolicyViolation, "invalid command")
				return
			}
			if message.Type == TypeHeartbeatAck {
				continue
			}
			select {
			case commands <- message:
			default:
				select {
				case readErr <- errors.New("camera command queue is full"):
				default:
				}
				_ = conn.Close(websocket.StatusTryAgainLater, "command queue full")
				return
			}
		}
	}()
	ticker := time.NewTicker(a.config.HeartbeatInterval)
	defer ticker.Stop()
	writeMu := sync.Mutex{}
	processed := map[string]Envelope{}
	processedIDs := make([]string, 0, 256)
	write := func(msg Envelope) error {
		writeCtx, writeCancel := context.WithTimeout(ctx, 4*time.Second)
		defer writeCancel()
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.Write(writeCtx, websocket.MessageText, mustJSON(msg))
	}
	sendHeartbeat := func() error {
		payload := a.status()
		if !validJSONObject(payload) {
			payload = json.RawMessage(`{}`)
		}
		return write(Envelope{Version: ProtocolVersion, Type: TypeHeartbeat, DeviceID: a.config.DeviceID, CameraID: a.config.CameraID, Timestamp: time.Now().UTC(), Payload: payload})
	}
	if err := sendHeartbeat(); err != nil {
		return err
	}
	for {
		select {
		case <-parent.Done():
			return parent.Err()
		case err := <-readErr:
			if websocket.CloseStatus(err) == websocket.StatusPolicyViolation {
				return fmt.Errorf("%w: active device session was invalidated", ErrDeviceCredentialRejected)
			}
			return err
		case <-ticker.C:
			if err := sendHeartbeat(); err != nil {
				return err
			}
		case cmd := <-commands:
			if prior, exists := processed[cmd.RequestID]; exists {
				if prior.Command != cmd.Command {
					_ = conn.Close(websocket.StatusPolicyViolation, "duplicate request ID changed command")
					return errors.New("replayed request ID changed command")
				}
				accepted := true
				ack := Envelope{Version: ProtocolVersion, Type: TypeCommandAck, DeviceID: a.config.DeviceID, CameraID: a.config.CameraID, RequestID: cmd.RequestID, Timestamp: time.Now().UTC(), Command: cmd.Command, Success: &accepted, Payload: json.RawMessage(`{"accepted":true}`)}
				if err := write(ack); err != nil {
					return err
				}
				if err := write(prior); err != nil {
					return err
				}
				continue
			}
			accepted := true
			ack := Envelope{Version: ProtocolVersion, Type: TypeCommandAck, DeviceID: a.config.DeviceID, CameraID: a.config.CameraID, RequestID: cmd.RequestID, Timestamp: time.Now().UTC(), Command: cmd.Command, Success: &accepted, Payload: json.RawMessage(`{"accepted":true}`)}
			if err := write(ack); err != nil {
				return err
			}
			commandCtx, commandCancel := context.WithTimeout(ctx, a.config.CommandTimeout)
			payload, commandErr := a.handler(commandCtx, cmd.CameraID, cmd.Command, cmd.RequestID)
			commandCancel()
			success := commandErr == nil
			msg := Envelope{Version: ProtocolVersion, Type: TypeResult, DeviceID: a.config.DeviceID, CameraID: a.config.CameraID, RequestID: cmd.RequestID, Timestamp: time.Now().UTC(), Command: cmd.Command, Success: &success, Payload: payload}
			if !validJSONObject(msg.Payload) {
				msg.Payload = json.RawMessage(`{}`)
			}
			if commandErr != nil {
				msg.Error = &WireError{Code: "COMMAND_FAILED", Message: safeCommandError(cmd.Command)}
			}
			if err := write(msg); err != nil {
				return err
			}
			processed[cmd.RequestID] = msg
			processedIDs = append(processedIDs, cmd.RequestID)
			if len(processedIDs) > 256 {
				delete(processed, processedIDs[0])
				processedIDs = processedIDs[1:]
			}
		}
	}
}

func safeCommandError(command string) string {
	switch command {
	case CommandStartStream:
		return "stream could not be started"
	case CommandStopStream:
		return "stream could not be stopped"
	default:
		return "command could not be completed"
	}
}
