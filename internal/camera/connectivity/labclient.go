package cameraconnectivity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// LabClient is a private harness link from the client-only device agent to
// the RTSP simulator. It is not exposed to the middleware or subscriber UI.
type LabClient struct {
	base   string
	token  string
	client *http.Client
}

func NewLabClient(base, token string, timeout time.Duration) (*LabClient, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.TrimSpace(token) == "" || timeout <= 0 {
		return nil, errors.New("virtual camera simulator URL, token and positive timeout are required")
	}
	return &LabClient{base: strings.TrimRight(u.String(), "/"), token: token, client: &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (c *LabClient) Status(ctx context.Context, cameraID string) (json.RawMessage, error) {
	return c.call(ctx, http.MethodGet, "/v1/cameras/"+url.PathEscape(cameraID)+"/status", nil)
}
func (c *LabClient) Command(ctx context.Context, cameraID, command, requestID string) (json.RawMessage, error) {
	if !supportedCommand(command) {
		return nil, ErrForbidden
	}
	body, _ := json.Marshal(map[string]string{"command": command, "request_id": requestID})
	return c.call(ctx, http.MethodPost, "/v1/cameras/"+url.PathEscape(cameraID)+"/commands", body)
}
func (c *LabClient) call(ctx context.Context, method, path string, body []byte) (json.RawMessage, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return nil, errors.New("virtual camera simulator request failed")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, errors.New("virtual camera simulator is unavailable")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024+1))
	if err != nil || len(raw) > 64*1024 {
		return nil, errors.New("virtual camera simulator response is invalid")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errors.New("virtual camera simulator rejected the command")
	}
	if !json.Valid(raw) {
		return nil, errors.New("virtual camera simulator response is invalid")
	}
	return json.RawMessage(raw), nil
}
