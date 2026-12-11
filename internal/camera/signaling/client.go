package cameralink

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

func NewClient(baseURL, token string) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.TrimSpace(token) == "" {
		return nil, errors.New("camera control endpoint and token are required")
	}
	return &Client{baseURL: strings.TrimRight(u.String(), "/"), token: token, http: &http.Client{Timeout: 11 * time.Second}}, nil
}
func (c *Client) Status(ctx context.Context, cameraID string) (CameraStatus, error) {
	var value CameraStatus
	err := c.call(ctx, http.MethodGet, "/v1/cameras/"+url.PathEscape(cameraID)+"/status", nil, &value)
	return value, err
}
func (c *Client) Command(ctx context.Context, cameraID, command, requestID string) (Message, error) {
	if !validCommand(command) {
		return Message{}, errors.New("unsupported camera command")
	}
	var value Message
	err := c.call(ctx, http.MethodPost, "/v1/cameras/"+url.PathEscape(cameraID)+"/commands", map[string]string{"command": command, "request_id": requestID}, &value)
	return value, err
}
func (c *Client) call(ctx context.Context, method, path string, input, output any) error {
	var body *bytes.Reader
	if input == nil {
		body = bytes.NewReader(nil)
	} else {
		raw, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(req)
	if err != nil {
		return errors.New("camera control service unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("camera control request failed")
	}
	decoder := json.NewDecoder(http.MaxBytesReader(nil, response.Body, maxMessageBytes))
	return decoder.Decode(output)
}
