package rpc

import (
	"context"
	"encoding/json"
	"fmt"
)

// Endpoint describes a typed JSON RPC endpoint shared between server and client.
type Endpoint[Req, Resp any] struct {
	Method string
	Path   string
}

// Define declares a typed RPC endpoint.
func Define[Req, Resp any](method, path string) Endpoint[Req, Resp] {
	return Endpoint[Req, Resp]{
		Method: method,
		Path:   path,
	}
}

type errorBody struct {
	Error string `json:"error"`
}

// Call invokes the RPC endpoint over HTTP (using browser fetch in WASM, or net/http in native Go).
func (e Endpoint[Req, Resp]) Call(ctx context.Context, req Req) (Resp, error) {
	var zero Resp
	payload, err := json.Marshal(req)
	if err != nil {
		return zero, fmt.Errorf("rpc: marshal request: %w", err)
	}

	status, body, err := doJSONRequest(ctx, e.Method, e.Path, payload)
	if err != nil {
		return zero, err
	}
	if status < 200 || status >= 300 {
		var eb errorBody
		if json.Unmarshal(body, &eb) == nil && eb.Error != "" {
			return zero, fmt.Errorf("%s", eb.Error)
		}
		return zero, fmt.Errorf("rpc: %s %s failed with status %d", e.Method, e.Path, status)
	}

	var resp Resp
	if len(body) > 0 {
		if err := json.Unmarshal(body, &resp); err != nil {
			return zero, fmt.Errorf("rpc: decode response: %w", err)
		}
	}
	return resp, nil
}
