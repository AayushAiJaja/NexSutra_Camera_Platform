package cameralink

import (
	"encoding/json"
	"errors"
	"strings"
)

const ProtocolVersion = 1

const (
	TypeCommand         = "command"
	TypeCommandResponse = "command_response"
	TypeHeartbeat       = "heartbeat"
	TypeStatus          = "status"
)

const (
	CommandGetStatus       = "get_status"
	CommandGetCapabilities = "get_capabilities"
	CommandStartStream     = "start_stream"
	CommandStopStream      = "stop_stream"
	CommandPing            = "ping"
)

type Message struct {
	Version   int             `json:"version"`
	Type      string          `json:"type"`
	RequestID string          `json:"request_id,omitempty"`
	CameraID  string          `json:"camera_id"`
	Command   string          `json:"command,omitempty"`
	Success   bool            `json:"success,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	Error     *MessageError   `json:"error,omitempty"`
}

type MessageError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (m Message) Validate(maxBytes int) error {
	if len(m.CameraID) == 0 || len(m.CameraID) > 128 || strings.TrimSpace(m.CameraID) != m.CameraID {
		return errors.New("invalid camera_id")
	}
	if m.Version != ProtocolVersion {
		return errors.New("unsupported protocol version")
	}
	switch m.Type {
	case TypeCommand:
		if !validRequestID(m.RequestID) || !validCommand(m.Command) || !validObject(m.Payload) || m.Success || m.Error != nil {
			return errors.New("invalid command envelope")
		}
	case TypeCommandResponse:
		if !validRequestID(m.RequestID) || !validCommand(m.Command) || (m.Success == (m.Error != nil)) || !validObject(m.Payload) {
			return errors.New("invalid command response envelope")
		}
	case TypeHeartbeat:
		if m.RequestID != "" || m.Command != "" || m.Success || m.Error != nil || !validObject(m.Payload) {
			return errors.New("invalid heartbeat envelope")
		}
	case TypeStatus:
		if m.RequestID != "" || m.Command != "" || m.Success || m.Error != nil || !validObject(m.Payload) {
			return errors.New("invalid status envelope")
		}
		if err := validateStatusPayload(m.Payload); err != nil {
			return err
		}
	default:
		return errors.New("unsupported message type")
	}
	encoded, err := json.Marshal(m)
	if err != nil || len(encoded) > maxBytes {
		return errors.New("message exceeds size limit")
	}
	return nil
}

func validateStatusPayload(raw json.RawMessage) error {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return errors.New("invalid status payload")
	}
	if _, ok := fields["streaming"]; !ok {
		return errors.New("status payload is missing streaming state")
	}
	var payload struct {
		Streaming   bool   `json:"streaming"`
		StreamState string `json:"stream_state"`
		StreamError string `json:"stream_error"`
	}
	if err := decodeStrict(raw, &payload); err != nil {
		return errors.New("invalid status payload")
	}
	switch payload.StreamState {
	case "STREAMING":
		if !payload.Streaming {
			return errors.New("streaming state is contradictory")
		}
		return nil
	case "STARTING", "STOPPING", "STOPPED", "FAILED":
		if payload.Streaming {
			return errors.New("streaming state is contradictory")
		}
		return nil
	case "":
		return errors.New("status payload is missing stream state")
	default:
		return errors.New("unsupported stream state")
	}
}

func validRequestID(id string) bool {
	return id != "" && len(id) <= 128 && strings.TrimSpace(id) == id
}

func validObject(raw json.RawMessage) bool {
	if len(raw) == 0 || len(raw) > maxMessageBytes {
		return false
	}
	var value map[string]json.RawMessage
	return json.Unmarshal(raw, &value) == nil && value != nil
}

func validCommand(command string) bool {
	switch command {
	case CommandGetStatus, CommandGetCapabilities, CommandStartStream, CommandStopStream, CommandPing:
		return true
	default:
		return false
	}
}
