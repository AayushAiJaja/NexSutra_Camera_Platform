package cameralink

import (
	"context"
	"encoding/json"
)

// APIClient adapts the signaling/control client to the HTTP API's transport-
// neutral JSON boundary. The API package does not depend on Pion or this
// camera transport package.
type APIClient struct{ client *Client }

func NewAPIClient(client *Client) *APIClient { return &APIClient{client: client} }

func (c *APIClient) Status(ctx context.Context, cameraID string) (json.RawMessage, error) {
	value, err := c.client.Status(ctx, cameraID)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (c *APIClient) Command(ctx context.Context, cameraID, command, requestID string) (json.RawMessage, error) {
	value, err := c.client.Command(ctx, cameraID, command, requestID)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
