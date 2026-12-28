package frontend

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestDecodeCommand(t *testing.T) {
	const find = "\x40\x00\x00"
	for _, tc := range []struct {
		name, frame, code string
		requestID         uint32
	}{
		{name: "ok", frame: find + `{"request_id":7,"extra":1,"data":{"game_code":"g"}}`, requestID: 7},
		{name: "short", frame: "\x40\x00", code: CodeInvalidFrame},
		{name: "unknown opcode", frame: "\x99\x00\x00{}", code: CodeInvalidFrame},
		{name: "peer id", frame: "\x40\x00\x01" + `{"request_id":7,"data":{}}`, code: CodeInvalidFrame, requestID: 7},
		{name: "zero id", frame: find + `{"request_id":0,"data":{}}`, code: CodeInvalidRequest},
		{name: "string id", frame: find + `{"request_id":"1","data":{}}`, code: CodeInvalidRequest},
		{name: "duplicate id", frame: find + `{"request_id":1,"request_id":2,"data":{}}`, code: CodeInvalidRequest},
		{name: "no data", frame: find + `{"request_id":1}`, code: CodeInvalidRequest, requestID: 1},
		{name: "unknown field", frame: find + `{"request_id":1,"data":{"user_id":"forged"}}`, code: CodeInvalidRequest, requestID: 1},
		{name: "trailing", frame: find + `{"request_id":1,"data":{}}x`, code: CodeInvalidRequest, requestID: 1},
		{name: "too deep", frame: find + `{"request_id":1,"data":{"user_data":` + strings.Repeat("[", 16) + strings.Repeat("]", 16) + `}}`, code: CodeInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd, _, _, rejected := decodeCommand([]byte(tc.frame))
			code := ""
			if rejected != nil {
				code, cmd = rejected.code, rejected.command
			}
			var id uint32
			if cmd.requestID != nil {
				id = *cmd.requestID
			}
			if code != tc.code || id != tc.requestID {
				t.Fatalf("got code %q id %d", code, id)
			}
		})
	}
}

func TestHandshakeAndPing(t *testing.T) {
	server := NewServer(nil, nil, nil, nil, nil, Options{}, nil)
	srv := httptest.NewServer(http.HandlerFunc(server.handleWS))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	if _, response, err := websocket.Dial(ctx, url, nil); err == nil || response == nil || response.StatusCode != http.StatusBadRequest {
		t.Fatal("handshake without subprotocol must be rejected")
	}
	ws, _, err := websocket.Dial(ctx, url, testDialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := ws.CloseNow(); err != nil {
			t.Log(err)
		}
	}()
	if err := ws.Write(ctx, websocket.MessageBinary, []byte("\x30\x00\x0012345678")); err != nil {
		t.Fatal(err)
	}
	_, pong, err := ws.Read(ctx)
	if err != nil || string(pong) != "\x31\x00\x0012345678" {
		t.Fatalf("pong %q: %v", pong, err)
	}
	if err := ws.Write(ctx, websocket.MessageText, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	var rejected ErrorMessage
	if err := readTestMessage(ctx, ws, &rejected); err != nil || rejected.Code != CodeInvalidFrame {
		t.Fatalf("text frame: %v %v", rejected, err)
	}
}
