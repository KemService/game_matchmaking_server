package admin

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestGameCodeStoredLowerCase(t *testing.T) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(`{"game_code":"  Chess_VN ","name":"Chess","status":"enabled","modes":[]}`), &obj); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	g, ok := (&API{}).parseGameBody(w, obj, "", false)
	if !ok {
		t.Fatalf("rejected: %s", w.Body.String())
	}
	if g.GameCode != "chess_vn" {
		t.Fatalf("game_code = %q", g.GameCode)
	}
}
