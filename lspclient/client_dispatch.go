package lspclient

import "encoding/json"

const (
	invalidHandlerResultMessage = "handler returned a non-JSON result"
	jsonRPCInternalErrorCode    = -32603
)

// dispatch identifies the message type and routes it to the corresponding handler logic.
func (c *Client) dispatch(body []byte) {
	var probe struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		c.logger.Debug("LSP: failed to parse message")
		return
	}
	if probe.Method != "" && len(probe.ID) == 0 {
		c.dispatchNotificationBody(body)
		return
	}
	if probe.Method != "" && len(probe.ID) > 0 {
		c.dispatchRequestBody(body)
		return
	}
	var resp jsonRPCResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		c.logger.Debug("LSP: failed to parse response")
		return
	}
	if ch, ok := c.pending.Load(resp.ID); ok {
		select {
		case ch.(chan *jsonRPCResponse) <- &resp:
		default:
		}
	}
}

// dispatchNotificationBody handles notification messages from the server.
func (c *Client) dispatchNotificationBody(body []byte) {
	var notif struct {
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(body, &notif); err != nil {
		return
	}
	c.notifMu.RLock()
	handler, ok := c.notifMap[notif.Method]
	c.notifMu.RUnlock()
	if !ok {
		return
	}
	defer func() {
		if recover() != nil {
			c.logger.Debug("LSP: notification handler panicked")
		}
	}()
	handler(notif.Method, notif.Params)
}

// dispatchRequestBody handles reverse requests initiated by the server and writes back responses.
func (c *Client) dispatchRequestBody(body []byte) {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return
	}
	c.reqMu.RLock()
	handler, ok := c.reqMap[req.Method]
	c.reqMu.RUnlock()
	type response struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  json.RawMessage `json:"result,omitempty"`
		Error   *JSONRPCError   `json:"error,omitempty"`
	}
	resp := response{JSONRPC: JSONRPCVersion, ID: req.ID}
	if !ok {
		resp.Error = &JSONRPCError{Code: -32601, Message: "method not found: " + req.Method}
		_ = c.send(resp)
		return
	}
	defer func() {
		if recover() != nil {
			resp.Error = &JSONRPCError{Code: jsonRPCInternalErrorCode, Message: "handler panicked"}
		}
		_ = c.send(resp)
	}()
	result, err := handler(req.Method, req.Params)
	if err != nil {
		resp.Error = err
		return
	}
	encoded, marshalErr := json.Marshal(result)
	if marshalErr != nil {
		resp.Error = &JSONRPCError{Code: jsonRPCInternalErrorCode, Message: invalidHandlerResultMessage}
		return
	}
	resp.Result = encoded
}
