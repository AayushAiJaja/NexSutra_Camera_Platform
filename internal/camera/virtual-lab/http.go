package virtualcameralab

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

type Server struct {
	manager *Manager
	token   string
	hooks   bool
}

func NewServer(manager *Manager, token string, hooks bool) (*Server, error) {
	if manager == nil || strings.TrimSpace(token) == "" {
		return nil, errors.New("virtual camera manager and control token are required")
	}
	if hooks && manager.config.Environment != "development" {
		return nil, errors.New("test hooks require development mode")
	}
	return &Server{manager: manager, token: token, hooks: hooks}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /v1/cameras", s.auth(s.list))
	mux.HandleFunc("GET /v1/cameras/{cameraID}", s.auth(s.read))
	mux.HandleFunc("GET /v1/cameras/{cameraID}/profiles", s.auth(s.profiles))
	mux.HandleFunc("GET /v1/cameras/{cameraID}/capabilities", s.auth(s.capabilities))
	mux.HandleFunc("GET /v1/cameras/{cameraID}/status", s.auth(s.status))
	mux.HandleFunc("POST /v1/cameras/{cameraID}/commands", s.auth(s.command))
	if s.hooks {
		mux.HandleFunc("POST /lab/v1/cameras/{cameraID}/fault", s.auth(s.fault))
	}
	return mux
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		provided := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if len(provided) != len(s.token) || subtle.ConstantTimeCompare([]byte(provided), []byte(s.token)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next(w, r)
	}
}

type SourceCamera struct {
	CameraID    string `json:"source_camera_id"`
	Label       string `json:"label"`
	Vendor      string `json:"vendor"`
	Product     string `json:"product"`
	Online      bool   `json:"connected"`
	ProfileID   string `json:"source_profile_ref"`
	ProfileName string `json:"profile_label"`
	Codec       string `json:"codec"`
	Width       int    `json:"pixel_width"`
	Height      int    `json:"pixel_height"`
	FPS         int    `json:"frames_per_second"`
	RTSPPath    string `json:"publisher_path"`
}

func (s *Server) sourceCamera(id string) (SourceCamera, Runtime, error) {
	var cfg CameraConfig
	found := false
	for _, item := range s.manager.Configured() {
		if item.ID == id {
			cfg = item
			found = true
			break
		}
	}
	if !found {
		return SourceCamera{}, Runtime{}, ErrNotFound
	}
	status, err := s.manager.Status(id)
	if err != nil {
		return SourceCamera{}, Runtime{}, err
	}
	return SourceCamera{CameraID: cfg.ID, Label: cfg.DisplayName, Vendor: cfg.Manufacturer, Product: cfg.Model, Online: status.State == "online", ProfileID: cfg.ProfileID, ProfileName: cfg.ProfileName, Codec: "H264", Width: cfg.Width, Height: cfg.Height, FPS: cfg.FPS, RTSPPath: cfg.RTSPPath}, status, nil
}
func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	items := make([]SourceCamera, 0)
	for _, cfg := range s.manager.Configured() {
		item, _, err := s.sourceCamera(cfg.ID)
		if err != nil {
			writeJSON(w, 503, map[string]string{"error": "camera state unavailable"})
			return
		}
		items = append(items, item)
	}
	writeJSON(w, 200, map[string]any{"records": items})
}
func (s *Server) read(w http.ResponseWriter, r *http.Request) {
	item, _, err := s.sourceCamera(r.PathValue("cameraID"))
	if err != nil {
		writeSourceError(w, err)
		return
	}
	writeJSON(w, 200, item)
}
func (s *Server) profiles(w http.ResponseWriter, r *http.Request) {
	item, _, err := s.sourceCamera(r.PathValue("cameraID"))
	if err != nil {
		writeSourceError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"profiles": []any{map[string]any{"profile_ref": item.ProfileID, "profile_label": item.ProfileName, "codec": item.Codec, "pixel_width": item.Width, "pixel_height": item.Height, "frames_per_second": item.FPS}}})
}
func (s *Server) capabilities(w http.ResponseWriter, r *http.Request) {
	item, _, err := s.sourceCamera(r.PathValue("cameraID"))
	if err != nil {
		writeSourceError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"camera_ref": item.CameraID, "features": []any{map[string]string{"feature": "DEVICE_MANAGEMENT", "device": "SUPPORTED", "read": "SUPPORTED"}, map[string]string{"feature": "MEDIA", "device": "UNSUPPORTED", "read": "UNSUPPORTED"}, map[string]string{"feature": "PTZ", "device": "UNSUPPORTED", "read": "UNSUPPORTED"}, map[string]string{"feature": "EVENTS", "device": "UNSUPPORTED", "read": "UNSUPPORTED"}, map[string]string{"feature": "IMAGING", "device": "UNSUPPORTED", "read": "UNSUPPORTED"}}})
}
func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	_, status, err := s.sourceCamera(r.PathValue("cameraID"))
	if err != nil {
		writeSourceError(w, err)
		return
	}
	writeJSON(w, 200, status)
}

func (s *Server) command(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var body struct {
		Command   string `json:"command"`
		RequestID string `json:"request_id"`
	}
	if decodeStrict(r.Body, &body) != nil {
		writeJSON(w, 400, map[string]string{"error": "invalid command request"})
		return
	}
	id := r.PathValue("cameraID")
	if len(body.RequestID) > 128 || strings.TrimSpace(body.RequestID) != body.RequestID {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request ID"})
		return
	}
	var payload any
	var err error
	switch body.Command {
	case "get_status", "ping":
		_, payload, err = s.statusValue(id)
	case "get_capabilities":
		_, _, err = s.sourceCamera(id)
		payload = map[string]any{"ptz": false, "events": false, "imaging": false, "streaming": false}
	case "start_stream":
		payload, err = s.manager.Start(r.Context(), id)
	case "stop_stream":
		payload, err = s.manager.Stop(id)
	default:
		err = errors.New("unsupported command")
	}
	if err != nil {
		writeJSON(w, 200, map[string]any{"version": 1, "type": "command_response", "request_id": body.RequestID, "camera_id": id, "command": body.Command, "success": false, "payload": map[string]any{}, "error": map[string]string{"code": "COMMAND_FAILED", "message": safeError(err)}})
		return
	}
	writeJSON(w, 200, map[string]any{"version": 1, "type": "command_response", "request_id": body.RequestID, "camera_id": id, "command": body.Command, "success": true, "payload": payload})
}
func (s *Server) statusValue(id string) (Runtime, any, error) {
	_, status, err := s.sourceCamera(id)
	return status, status, err
}

func (s *Server) fault(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var body struct {
		Action string `json:"action"`
	}
	if decodeStrict(r.Body, &body) != nil {
		writeJSON(w, 400, map[string]string{"error": "invalid lab action"})
		return
	}
	status, err := s.manager.SetFault(r.PathValue("cameraID"), body.Action)
	if err != nil {
		writeSourceError(w, err)
		return
	}
	writeJSON(w, 200, status)
}

func decodeStrict(r io.Reader, target any) error {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return errors.New("extra JSON")
	}
	return nil
}
func writeSourceError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNotFound) {
		writeJSON(w, 404, map[string]string{"error": "not found"})
		return
	}
	writeJSON(w, 503, map[string]string{"error": safeError(err)})
}
func safeError(err error) string {
	if errors.Is(err, ErrNotFound) {
		return "camera not found"
	}
	return "camera lab operation unavailable"
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
