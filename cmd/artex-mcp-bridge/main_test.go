package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Autumn-27/artex/sandbox"
	actool "github.com/Autumn-27/norma/tool"
)

type fixtureTool struct {
	actool.CoreTool
	call func(context.Context) (actool.Result, error)
}

func (fixtureTool) Name() string                { return "fixture" }
func (fixtureTool) Description() string         { return "test" }
func (fixtureTool) InputSchema() map[string]any { return map[string]any{"type": "object"} }
func (f fixtureTool) Call(ctx context.Context, _ json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
	return f.call(ctx)
}

func TestBridgeRequestsAndSessionReset(t *testing.T) {
	for _, tc := range []struct {
		name   string
		call   func(context.Context) (actool.Result, error)
		probe  error
		reset  bool
		status int
	}{
		{"success", func(context.Context) (actool.Result, error) { return actool.Text("ok"), nil }, nil, false, 200},
		{"tool error keeps session", func(context.Context) (actool.Result, error) { return actool.Errorf("invalid input"), nil }, nil, false, 200},
		{"dead connection", func(context.Context) (actool.Result, error) { return actool.Errorf("disconnected"), nil }, errors.New("dead"), true, 200},
		{"call failure", func(context.Context) (actool.Result, error) {
			return actool.Result{}, errors.New("secret must not escape")
		}, nil, true, 200},
		{"deadline", func(ctx context.Context) (actool.Result, error) { <-ctx.Done(); return actool.Result{}, ctx.Err() }, nil, true, 200},
		{"oversized", func(context.Context) (actool.Result, error) {
			return actool.Text(strings.Repeat("x", sandbox.MCPMaxBytes+1)), nil
		}, nil, false, 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			timeout := 5000
			if tc.name == "deadline" {
				timeout = 20
			}
			h := bridgeHandler("server", nil, map[string]actool.CoreTool{"fixture": fixtureTool{call: tc.call}}, func(context.Context) error { return tc.probe })
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("POST", "/rpc", strings.NewReader(fmt.Sprintf(`{"server":"server","method":"call","name":"fixture","input":{},"timeout_ms":%d}`, timeout))))
			if w.Code != tc.status {
				t.Fatalf("status %d", w.Code)
			}
			if w.Code == 200 {
				var out sandbox.MCPResponse
				if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Reset != tc.reset {
					t.Fatalf("response %s", w.Body.String())
				}
			}
			if strings.Contains(w.Body.String(), "secret must not escape") {
				t.Fatal("leaked transport error")
			}
		})
	}
	h := bridgeHandler("server", []sandbox.MCPTool{{Name: "fixture"}}, nil, nil)
	for _, body := range []string{`invalid`, `{"server":"other","timeout_ms":20}`, `{"server":"server","timeout_ms":0}`} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/rpc", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatal("invalid request accepted")
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/rpc", strings.NewReader(`{"server":"server","method":"list","timeout_ms":20}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "fixture") {
		t.Fatal("tool listing failed")
	}
}

// A call that runs out of time while another call holds the bridge must still
// get an answer. An empty body with status 200 is what a caller sees when the
// bridge is broken, so the caller cannot tell the two apart.
func TestWaitingCallTimesOutWithAResponse(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	blocking := fixtureTool{call: func(context.Context) (actool.Result, error) {
		once.Do(func() { close(started) })
		<-release
		return actool.Text("ok"), nil
	}}
	h := bridgeHandler("server", nil, map[string]actool.CoreTool{"fixture": blocking}, nil)

	inFlight := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/rpc", strings.NewReader(`{"server":"server","method":"call","name":"fixture","input":{},"timeout_ms":5000}`)))
		inFlight <- w.Code
	}()
	<-started

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/rpc", strings.NewReader(`{"server":"server","method":"call","name":"fixture","input":{},"timeout_ms":20}`)))
	close(release)
	if code := <-inFlight; code != 200 {
		t.Fatalf("in-flight call finished with status %d", code)
	}

	var out sandbox.MCPResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Error == "" {
		t.Fatalf("a call that timed out behind the in-flight call got status %d and body %q; it needs the same response shape as every other outcome", w.Code, w.Body.String())
	}
	if out.Reset {
		t.Fatal("a call that never ran must not reset the session")
	}
}
