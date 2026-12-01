package lspclient

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/winezer0/semantic/internal/logging"
)

type memoryWriter struct {
	bytes.Buffer
	err error
}

// Write permits a deterministic protocol write failure.
func (writer *memoryWriter) Write(body []byte) (int, error) {
	if writer.err != nil {
		return 0, writer.err
	}
	return writer.Buffer.Write(body)
}

// Close releases the isolated in-memory writer.
func (*memoryWriter) Close() error { return nil }

// isolatedClient creates an unstarted dispatcher for single-message unit tests.
func isolatedClient(writer io.WriteCloser) *Client {
	return &Client{stdin: writer, logger: logging.Nop(), done: make(chan struct{}), shutdownDone: make(chan struct{}), notifMap: make(map[string]NotificationHandler), reqMap: make(map[string]RequestHandler), CallTimeout: time.Millisecond}
}

// TestDispatchPreservesRequestIdentity verifies callbacks, reverse errors and response routing.
func TestDispatchPreservesRequestIdentity(t *testing.T) {
	for _, scenario := range []struct {
		name, request, want string
		handler             RequestHandler
	}{
		{"null success", `{"id":"progress","method":"lookup"}`, `{"jsonrpc":"2.0","id":"progress","result":null}`, func(string, json.RawMessage) (any, *JSONRPCError) { return nil, nil }},
		{"invalid result", `{"id":7,"method":"lookup"}`, `{"jsonrpc":"2.0","id":7,"error":{"code":-32603,"message":"handler returned a non-JSON result"}}`, func(string, json.RawMessage) (any, *JSONRPCError) { return make(chan int), nil }},
		{"success", `{"id":"opaque","method":"lookup","params":{"name":"main"}}`, `{"jsonrpc":"2.0","id":"opaque","result":"resolved"}`, func(string, json.RawMessage) (any, *JSONRPCError) { return "resolved", nil }},
		{"error", `{"id":7,"method":"lookup"}`, `{"jsonrpc":"2.0","id":7,"error":{"code":-1,"message":"rejected"}}`, func(string, json.RawMessage) (any, *JSONRPCError) {
			return nil, &JSONRPCError{Code: -1, Message: "rejected"}
		}},
		{"panic", `{"id":7,"method":"lookup"}`, `{"jsonrpc":"2.0","id":7,"error":{"code":-32603,"message":"handler panicked"}}`, func(string, json.RawMessage) (any, *JSONRPCError) { panic("isolated handler panic") }},
		{"missing", `{"id":7,"method":"lookup"}`, `{"jsonrpc":"2.0","id":7,"error":{"code":-32601,"message":"method not found: lookup"}}`, nil},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			writer := &memoryWriter{}
			client := isolatedClient(writer)
			if scenario.handler != nil {
				client.OnRequest("lookup", scenario.handler)
			}
			client.dispatch([]byte(scenario.request))
			_, body, ok := strings.Cut(writer.String(), "\r\n\r\n")
			if !ok || body != scenario.want {
				t.Fatalf("response=%q, want %q", body, scenario.want)
			}
		})
	}
	client := isolatedClient(&memoryWriter{})
	var notification string
	client.OnNotification("notice", func(method string, params json.RawMessage) { notification = method + ":" + string(params) })
	client.dispatch([]byte(`{"method":"notice","params":{"ready":true}}`))
	if notification != `notice:{"ready":true}` {
		t.Fatal(notification)
	}
	client.OnNotification("panic", func(string, json.RawMessage) { panic("isolated notification panic") })
	client.dispatch([]byte(`{"method":"panic"}`))
	client.dispatch([]byte(`{"method":"unknown"}`))
	client.dispatch([]byte(`invalid`))
	client.dispatch([]byte(`{"id":"invalid-response-id"}`))
	responses := make(chan *jsonRPCResponse, 1)
	client.pending.Store(int64(3), responses)
	client.dispatch([]byte(`{"id":3,"result":"ok"}`))
	client.dispatch([]byte(`{"id":3,"result":"duplicate"}`))
	if got := string((<-responses).Result); got != `"ok"` {
		t.Fatal(got)
	}
}

// TestCallFailuresReleasePending verifies timeout, closed-server and write failures.
func TestCallFailuresReleasePending(t *testing.T) {
	for _, mode := range []string{"timeout", "closed", "write"} {
		t.Run(mode, func(t *testing.T) {
			writer := &memoryWriter{}
			client := isolatedClient(writer)
			if mode == "closed" {
				client.SimulateServerExit()
				client.SimulateServerExit()
			}
			if mode == "write" {
				writer.err = io.ErrClosedPipe
			}
			if err := client.Call("initialize", nil, nil); err == nil {
				t.Fatal("expected request failure")
			}
			client.pending.Range(func(any, any) bool { t.Error("pending request leaked"); return false })
		})
	}
	client := isolatedClient(&memoryWriter{})
	if err := client.Notify("invalid", make(chan int)); err == nil {
		t.Fatal("unmarshalable params accepted")
	}
	if got := (&JSONRPCError{Code: 7, Message: "failure"}).Error(); got != "LSP error 7: failure" {
		t.Fatal(got)
	}
}

// TestReadLoopTerminates verifies malformed frames and EOF finish the client once.
func TestReadLoopTerminates(t *testing.T) {
	for _, input := range []string{"", "Content-Length: invalid\r\n\r\n", "Ignored: header\r\n\r\n", "Content-Length: -1\r\n\r\n", "Content-Length: 10\r\n\r\n{}", "Content-Length: 2\r\n\r\n{}"} {
		t.Run(input, func(t *testing.T) {
			client := NewClientFromPipes(&memoryWriter{}, bufio.NewReader(strings.NewReader(input)), nil)
			select {
			case <-client.Done():
			case <-time.After(time.Second):
				t.Fatal("reader did not finish")
			}
			if err := client.Shutdown(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
				t.Fatal(err)
			}
		})
	}
}
