package frontend

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

// ErrorMessage là dạng phẳng mà readTestMessage trả cho response lỗi và match_failed.
type ErrorMessage struct {
	Type     string  `json:"type"`
	Code     string  `json:"code"`
	Message  string  `json:"message"`
	TicketID *string `json:"ticket_id"`
}

func testDialOptions() *websocket.DialOptions {
	return &websocket.DialOptions{Subprotocols: []string{Subprotocol}}
}

func testOpcode(name string) (byte, bool) {
	for opcode, known := range commandOpcodes {
		if known == name {
			return opcode, true
		}
	}
	return 0, false
}

// writeTestCommand nhận lệnh dạng {"type":..., ...data} và gửi frame mm.v1.
func writeTestCommand(ctx context.Context, ws *websocket.Conn, body any) error {
	raw, ok := body.([]byte)
	if !ok {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return err
		}
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	var name string
	if err := json.Unmarshal(data["type"], &name); err != nil {
		return err
	}
	delete(data, "type")
	if name == "ping" {
		return ws.Write(ctx, websocket.MessageBinary, encodeFrame(opPing, make([]byte, pingSize)))
	}
	opcode, ok := testOpcode(name)
	if !ok {
		return fmt.Errorf("unknown command %q", name)
	}
	payload, err := json.Marshal(map[string]any{"request_id": 1, "data": data})
	if err != nil {
		return err
	}
	return ws.Write(ctx, websocket.MessageBinary, encodeFrame(opcode, payload))
}

// readTestRaw đọc frame kế tiếp và đổi về JSON phẳng {"type":...}.
// Response thành công không có data được bỏ qua.
func readTestRaw(ctx context.Context, ws *websocket.Conn) ([]byte, error) {
	for {
		kind, frame, err := ws.Read(ctx)
		if err != nil {
			return nil, err
		}
		if kind != websocket.MessageBinary || len(frame) < headerSize {
			return nil, fmt.Errorf("invalid server frame %q", frame)
		}
		payload := frame[headerSize:]
		var out map[string]any
		switch frame[0] {
		case opPong:
			out = map[string]any{"type": "pong"}
		case opResponse:
			var response struct {
				Action       string         `json:"action"`
				Success      bool           `json:"success"`
				ErrorCode    string         `json:"error_code"`
				ErrorMessage string         `json:"error_message"`
				Data         map[string]any `json:"data"`
			}
			if err := json.Unmarshal(payload, &response); err != nil {
				return nil, err
			}
			switch {
			case !response.Success:
				out = map[string]any{"type": "error", "code": response.ErrorCode, "message": response.ErrorMessage}
			case response.Data == nil:
				continue
			default:
				out = response.Data
				switch response.Action {
				case "AUTHENTICATE":
					out["type"] = "authenticated"
				case "LIST_GAMES":
					out["type"] = "game_list"
				case "LIST_CUSTOM_MATCHES":
					out["type"] = "custom_match_list"
				case "LIST_SOLO_MATCH_MODES", "LIST_TEAM_MATCH_MODES", "LIST_CUSTOM_MATCH_MODES":
					out["type"] = "mode_list"
				default:
					return nil, fmt.Errorf("unexpected response data for %s", strings.ToLower(response.Action))
				}
			}
		default:
			var event struct {
				Data map[string]any `json:"data"`
			}
			if err := json.Unmarshal(payload, &event); err != nil {
				return nil, err
			}
			out = event.Data
			for name, opcode := range eventOpcodes {
				if opcode == frame[0] {
					out["type"] = name
				}
			}
			if out["type"] == "match_failed" {
				out["type"], out["code"], out["message"] = "error", out["error_code"], out["error_message"]
			}
		}
		return json.Marshal(out)
	}
}

func readTestMessage(ctx context.Context, ws *websocket.Conn, v any) error {
	raw, err := readTestRaw(ctx, ws)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// authenticate xác thực kết nối và trả user_id; token rỗng là mode không xác thực.
func authenticate(t *testing.T, ctx context.Context, ws *websocket.Conn, token string) string {
	t.Helper()
	body := map[string]any{"type": "authenticate"}
	if token != "" {
		body["access_token"] = token
	}
	if err := writeTestCommand(ctx, ws, body); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Type   string `json:"type"`
		UserID string `json:"user_id"`
		Code   string `json:"code"`
	}
	if err := readTestMessage(ctx, ws, &response); err != nil || response.Type != "authenticated" || response.UserID == "" {
		t.Fatalf("authenticate: %+v, %v", response, err)
	}
	return response.UserID
}
