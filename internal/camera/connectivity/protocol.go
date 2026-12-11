package cameraconnectivity

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

const ProtocolVersion = 1
const MaxMessageBytes = 16 * 1024

const (
	TypeHeartbeat    = "heartbeat"
	TypeHeartbeatAck = "heartbeat_ack"
	TypeCommand      = "command"
	TypeCommandAck   = "command_ack"
	TypeResult       = "command_result"
)

const (
	CommandGetStatus       = "get_status"
	CommandGetCapabilities = "get_capabilities"
	CommandStartStream     = "start_stream"
	CommandStopStream      = "stop_stream"
	CommandPing            = "ping"
)

type Envelope struct {
	Version   int             `json:"version"`
	Type      string          `json:"type"`
	DeviceID  string          `json:"device_id"`
	CameraID  string          `json:"camera_id"`
	RequestID string          `json:"request_id,omitempty"`
	Timestamp time.Time       `json:"timestamp"`
	Command   string          `json:"command,omitempty"`
	Success   *bool           `json:"success,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	Error     *WireError      `json:"error,omitempty"`
}

type WireError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (m Envelope) Validate() error {
	if m.Version != ProtocolVersion || !safeIdentifier(m.DeviceID) || !safeIdentifier(m.CameraID) || m.Timestamp.IsZero() {
		return errors.New("invalid device message identity, version, or timestamp")
	}
	switch m.Type {
	case TypeHeartbeat:
		if m.RequestID != "" || m.Command != "" || m.Success != nil || m.Error != nil || !validJSONObject(m.Payload) {
			return errors.New("invalid heartbeat envelope")
		}
	case TypeHeartbeatAck:
		if m.RequestID != "" || m.Command != "" || m.Success != nil || m.Error != nil || !validJSONObject(m.Payload) {
			return errors.New("invalid heartbeat acknowledgment envelope")
		}
	case TypeCommand:
		if !safeIdentifier(m.RequestID) || !supportedCommand(m.Command) || m.Success != nil || m.Error != nil || !validJSONObject(m.Payload) {
			return errors.New("invalid command envelope")
		}
	case TypeCommandAck:
		if !safeIdentifier(m.RequestID) || !supportedCommand(m.Command) || m.Success == nil || m.Error != nil || !validJSONObject(m.Payload) {
			return errors.New("invalid command acknowledgment envelope")
		}
	case TypeResult:
		if !safeIdentifier(m.RequestID) || !supportedCommand(m.Command) || m.Success == nil || (*m.Success == (m.Error != nil)) || !validJSONObject(m.Payload) {
			return errors.New("invalid command result envelope")
		}
	default:
		return errors.New("unsupported device message type")
	}
	return nil
}

func DecodeEnvelope(raw []byte) (Envelope, error) {
	if len(raw) == 0 || len(raw) > MaxMessageBytes {
		return Envelope{}, errors.New("device message exceeds the size limit")
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var message Envelope
	if err := decoder.Decode(&message); err != nil {
		return Envelope{}, errors.New("invalid device message")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return Envelope{}, errors.New("device message must contain one JSON object")
	}
	if err := message.Validate(); err != nil {
		return Envelope{}, err
	}
	return message, nil
}

func validJSONObject(raw json.RawMessage) bool {
	if len(raw) == 0 || len(raw) > MaxMessageBytes {
		return false
	}
	var obj map[string]json.RawMessage
	return json.Unmarshal(raw, &obj) == nil && obj != nil
}

func safeIdentifier(value string) bool {
	if value == "" || len(value) > 128 || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '-' && r != '_' && r != '.' {
			return false
		}
	}
	return true
}

func supportedCommand(command string) bool {
	switch command {
	case CommandGetStatus, CommandGetCapabilities, CommandStartStream, CommandStopStream, CommandPing:
		return true
	}
	return false
}
