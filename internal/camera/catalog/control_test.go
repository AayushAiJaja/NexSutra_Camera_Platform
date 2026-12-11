package cameras

import (
	"context"
	"encoding/json"
	"testing"
)

type controlStub string

func (s controlStub) Status(context.Context, string) (json.RawMessage, error) {
	return json.RawMessage(`{"selected":"` + string(s) + `"}`), nil
}
func (s controlStub) Command(context.Context, string, string, string) (json.RawMessage, error) {
	return json.RawMessage(`{"selected":"` + string(s) + `"}`), nil
}

func TestControlRouterUsesConfiguredCameraIDsAndFallback(t *testing.T) {
	router, err := NewControlRouter(controlStub("existing"), map[string]ControlService{"TM-CAM-0005": controlStub("lab")})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"TM-CAM-0005": "lab", "TM-CAM-0004": "existing"} {
		raw, err := router.Status(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Selected string `json:"selected"`
		}
		if json.Unmarshal(raw, &got) != nil || got.Selected != want {
			t.Fatalf("camera %s selected %s; want %s", id, got.Selected, want)
		}
	}
}
