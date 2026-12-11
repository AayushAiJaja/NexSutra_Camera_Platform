package cameralink

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestMessageValidationRejectsUnknownCommandAndVersion(t *testing.T) {
	valid := Message{Version: ProtocolVersion, Type: TypeCommand, RequestID: "req-1", CameraID: "TM-CAM-0004", Command: CommandPing, Payload: json.RawMessage(`{}`)}
	if err := valid.Validate(maxMessageBytes); err != nil {
		t.Fatalf("valid command: %v", err)
	}
	valid.Command = "reboot"
	if err := valid.Validate(maxMessageBytes); err == nil {
		t.Fatal("unknown command was accepted")
	}
	valid.Command = CommandPing
	valid.Version = 2
	if err := valid.Validate(maxMessageBytes); err == nil {
		t.Fatal("unknown protocol version was accepted")
	}
}

func TestMessageValidationRequiresTypedStatusPayload(t *testing.T) {
	base := Message{Version: ProtocolVersion, Type: TypeStatus, CameraID: "camera", Payload: json.RawMessage(`{"streaming":false,"stream_state":"STOPPED"}`)}
	if err := base.Validate(maxMessageBytes); err != nil {
		t.Fatalf("valid status: %v", err)
	}
	for _, payload := range []string{
		`{}`,
		`{"streaming":false}`,
		`{"streaming":"false","stream_state":"STOPPED"}`,
		`{"streaming":false,"stream_state":"BROKEN"}`,
		`{"streaming":false,"stream_state":"STREAMING"}`,
		`{"streaming":false,"stream_state":"STOPPED","unexpected":true}`,
	} {
		message := base
		message.Payload = json.RawMessage(payload)
		if err := message.Validate(maxMessageBytes); err == nil {
			t.Errorf("invalid status payload accepted: %s", payload)
		}
	}
}

func TestCommandResponseRequiresCommandSpecificPayload(t *testing.T) {
	message := Message{Version: ProtocolVersion, Type: TypeCommandResponse, RequestID: "req", CameraID: "camera", Command: CommandPing, Success: true, Payload: json.RawMessage(`{"state":"online"}`)}
	if err := validateCommandPayload(message); err != nil {
		t.Fatalf("valid ping payload: %v", err)
	}
	for _, payload := range []string{`{}`, `{"state":true}`, `{"state":"online","unexpected":1}`} {
		message.Payload = json.RawMessage(payload)
		if err := validateCommandPayload(message); err == nil {
			t.Errorf("invalid ping payload accepted: %s", payload)
		}
	}
}

func TestWaitResponseTimesOut(t *testing.T) {
	ctx := context.Background()
	if _, err := waitCommandResponse(ctx, ctx, make(chan commandResult), 5*time.Millisecond); err != context.DeadlineExceeded {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
}

func TestNewAgentRejectsUnsafeSignalingURL(t *testing.T) {
	if _, err := NewAgent(AgentConfig{CameraID: "camera", Token: "token", SignalingURL: "http://user:pass@host/session"}); err == nil {
		t.Fatal("unsafe signaling URL was accepted")
	}
}

func TestNewAgentRequiresSecureSignalingOutsideDevelopment(t *testing.T) {
	base := AgentConfig{CameraID: "camera", Token: "token", SignalingURL: "ws://localhost/session"}
	if _, err := NewAgent(base); err == nil {
		t.Fatal("expected insecure signaling to be rejected by default")
	}
	base.SignalingURL = "wss://camera.example/session"
	if _, err := NewAgent(base); err != nil {
		t.Fatalf("secure signaling should be accepted: %v", err)
	}
	base.SignalingURL = "ws://localhost/session"
	base.Environment = "development"
	if _, err := NewAgent(base); err == nil {
		t.Fatal("development ws requires explicit opt-in")
	}
	base.AllowInsecureDevelopment = true
	if _, err := NewAgent(base); err != nil {
		t.Fatalf("explicit development ws should be accepted: %v", err)
	}
	base.Environment = "production"
	if _, err := NewAgent(base); err == nil {
		t.Fatal("production must reject insecure signaling opt-in")
	}
}

func TestNewAgentRequiresIdentityAndSignalingConfiguration(t *testing.T) {
	cases := []struct {
		name   string
		config AgentConfig
	}{
		{name: "missing camera ID", config: AgentConfig{Token: "token", SignalingURL: "ws://localhost/session"}},
		{name: "missing token", config: AgentConfig{CameraID: "camera", SignalingURL: "ws://localhost/session"}},
		{name: "missing signaling URL", config: AgentConfig{CameraID: "camera", Token: "token"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewAgent(tc.config); err == nil {
				t.Fatal("incomplete camera configuration was accepted")
			}
		})
	}
}
