package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func ok(data string) string {
	return `{"success":true,"error_code":"","error_message":"","data":` + data + `}`
}

func failed(code string) string {
	return `{"success":false,"error_code":"` + code + `","error_message":"","data":null}`
}

func newTestClient(t *testing.T, limit int, handler http.HandlerFunc) *HTTPUserAuthClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c, err := NewHTTPUserAuthClient(srv.URL, 5*time.Second, "key", limit)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func write(t *testing.T, w http.ResponseWriter, status int, body string) {
	w.WriteHeader(status)
	if _, err := io.WriteString(w, body); err != nil {
		t.Log(err)
	}
}

func TestAuthenticate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
		code   string
	}{
		{"valid", 200, ok(`{"user_id":"p"}`), nil, ""},
		{"missing ID", 200, ok(`{}`), ErrAuthUnavailable, "SERVICE_UNAVAILABLE"},
		{"old", 200, `{"valid":true,"user_id":"p"}`, ErrAuthUnavailable, "SERVICE_UNAVAILABLE"},
		{"invalid", 403, failed("INVALID_TOKEN"), ErrInvalidToken, "INVALID_TOKEN"},
		{"banned", 403, failed("USER_BANNED"), ErrUserBanned, "USER_BANNED"},
		{"service", 401, failed("UNAUTHORIZED"), ErrAuthUnavailable, "UNAUTHORIZED"},
		{"disabled game", 403, failed("GAME_DISABLED"), ErrAuthUnavailable, "GAME_DISABLED"},
		{"mismatch", 200, failed("INVALID_TOKEN"), ErrAuthUnavailable, "SERVICE_UNAVAILABLE"},
		{"success with code", 200, `{"success":true,"error_code":"OK","error_message":"","data":{"user_id":"p"}}`, ErrAuthUnavailable, "SERVICE_UNAVAILABLE"},
		{"bad JSON", 500, `{`, ErrAuthUnavailable, "SERVICE_UNAVAILABLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, 0, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if r.Method != "POST" || r.URL.Path != HTTPAuthPath || r.Header.Get("Authorization") != "Bearer key" ||
					json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 2 || body["access_token"] != "player" || body["game_code"] != "game" {
					t.Error("incorrect auth request")
				}
				write(t, w, tc.status, tc.body)
			})
			info, err := c.VerifyPlayer(t.Context(), "player", "game", false)
			if !errors.Is(err, tc.want) || (err != nil && ErrorCode(err) != tc.code) {
				t.Fatalf("unexpected error: %v", err)
			}
			if err == nil && (info.UserID != "p" || info.UserData != nil || info.DataVersion != nil) {
				t.Error("incorrect identity")
			}
		})
	}
}

func TestVerifyPlayerReadsData(t *testing.T) {
	var snapshot string
	c := newTestClient(t, 0, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == HTTPAuthPath {
			write(t, w, 200, ok(`{"user_id":"p"}`))
			return
		}
		if r.Method != "GET" || r.URL.Path != "/internal/users/p/data/game" || r.Header.Get("Authorization") != "Bearer key" {
			t.Error("incorrect data request")
		}
		write(t, w, 200, ok(snapshot))
	})
	snapshot = `{"user_data":{"mmr":42},"version":0}`
	info, err := c.VerifyPlayer(t.Context(), "player", "game", true)
	if err != nil || info.UserID != "p" || MMRFromUserData(info.UserData) != 42 || info.DataVersion == nil || *info.DataVersion != 0 {
		t.Fatalf("unexpected result: %v", err)
	}
	for _, bad := range []string{`{"user_data":{}}`, `{"version":1}`, `{"user_data":[],"version":1}`} {
		snapshot = bad
		if _, err := c.VerifyPlayer(t.Context(), "player", "game", true); !errors.Is(err, ErrAuthUnavailable) {
			t.Fatalf("%s accepted", bad)
		}
	}
}

func TestResponseLimit(t *testing.T) {
	large := ok(`{"user_data":{"v":"` + strings.Repeat("a", 1<<20) + `"},"version":3}`)
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == HTTPAuthPath {
			write(t, w, 200, ok(`{"user_id":"p"}`))
			return
		}
		write(t, w, 200, large)
	}
	for _, tc := range []struct {
		name  string
		limit int
		want  error
	}{
		{"default", 0, nil},
		{"exact", len(large), nil},
		{"too small", len(large) - 1, ErrAuthUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info, err := newTestClient(t, tc.limit, handler).VerifyPlayer(t.Context(), "player", "game", true)
			if !errors.Is(err, tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
			if err == nil && len(info.UserData) < 1<<20 {
				t.Error("incorrect data")
			}
		})
	}
}

// fakeAccounts giả lập API nhiều: token "t<id>" là người chơi "<id>".
type fakeAccounts struct {
	t     *testing.T
	limit int
	// errors giữ các mã lỗi lần lượt trả cho một user_id.
	errors map[string][]string
	lots   map[string][]int
	saved  []string
	// reverse trả kết quả ngược thứ tự đã gửi.
	reverse bool
}

func (f *fakeAccounts) item(userID, data string) map[string]any {
	out := map[string]any{"user_id": userID, "success": true, "error_code": "", "error_message": "", "data": json.RawMessage(data)}
	if queue := f.errors[userID]; len(queue) > 0 {
		f.errors[userID] = queue[1:]
		out["success"], out["error_code"], out["data"] = false, queue[0], nil
	}
	return out
}

func (f *fakeAccounts) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tokens []string         `json:"access_tokens"`
		Items  []UserDataUpdate `json:"items"`
	}
	if r.Method != "GET" {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			f.t.Error(err)
		}
	}
	var ids []string
	kind := r.Method
	switch kind {
	case "POST":
		for _, token := range req.Tokens {
			ids = append(ids, strings.TrimPrefix(token, "t"))
		}
	case "GET":
		ids = strings.Split(r.URL.Query().Get("user_ids"), ",")
	case "PUT":
		for _, item := range req.Items {
			ids = append(ids, item.UserID)
		}
	}
	f.lots[kind] = append(f.lots[kind], len(ids))
	items := make([]map[string]any, 0, len(ids))
	for i, id := range ids {
		switch {
		case i >= f.limit:
			items = append(items, map[string]any{"user_id": id, "success": false, "error_code": codeBatchLimit, "error_message": "", "data": nil})
		case kind == "POST":
			items = append(items, f.item(id, fmt.Sprintf(`{"user_id":%q}`, id)))
		default:
			item := f.item(id, `{"user_data":{"id":"`+id+`"},"version":2}`)
			if kind == "PUT" && item["success"] == true {
				f.saved = append(f.saved, id)
			}
			items = append(items, item)
		}
	}
	if kind == "POST" {
		for _, item := range items {
			delete(item, "user_id")
		}
	}
	if f.reverse {
		slices.Reverse(items)
	}
	data, err := json.Marshal(items)
	if err != nil {
		f.t.Error(err)
	}
	write(f.t, w, 200, ok(string(data)))
}

func players(n int) (ids []string, tokens []PlayerToken) {
	for i := range n {
		ids = append(ids, fmt.Sprint(i))
		tokens = append(tokens, PlayerToken{UserID: ids[i], AccessToken: "t" + ids[i]})
	}
	return ids, tokens
}

func newFake(t *testing.T, limit int) (*fakeAccounts, *HTTPUserAuthClient) {
	f := &fakeAccounts{t: t, limit: limit, errors: map[string][]string{}, lots: map[string][]int{}}
	return f, newTestClient(t, 0, f.ServeHTTP)
}

func TestVerifyPlayersBatch(t *testing.T) {
	for _, tc := range []struct {
		limit   int
		reverse bool
		lots    []int
	}{
		{maxBatch, false, []int{20, 1}},
		{maxBatch, true, []int{20, 1}},
		// user_service hạ giới hạn: phần dư được gửi lại ở lô sau.
		{8, false, []int{20, 13, 5}},
		{8, true, []int{20, 13, 5}},
	} {
		f, c := newFake(t, tc.limit)
		f.reverse = tc.reverse
		ids, tokens := players(21)
		// Token trùng chỉ gửi một lần.
		results := c.VerifyPlayers(t.Context(), append(tokens, tokens[0]), "game")
		for i, id := range append(ids, "0") {
			r := results[i]
			if r.Err != nil || r.UserID != id || string(r.UserData) != `{"id":"`+id+`"}` || r.DataVersion == nil || *r.DataVersion != 2 {
				t.Fatalf("player %d: %v", i, r.Err)
			}
		}
		if !slices.Equal(f.lots["POST"], tc.lots) || !slices.Equal(f.lots["GET"], tc.lots) {
			t.Fatalf("lots = %v", f.lots)
		}
	}
}

func TestVerifyPlayersErrors(t *testing.T) {
	f, c := newFake(t, maxBatch)
	_, tokens := players(3)

	// INTERNAL_ERROR được thử lại một lần.
	f.errors["1"] = []string{"INTERNAL_ERROR"}
	for _, r := range c.VerifyPlayers(t.Context(), tokens, "game") {
		if r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	if !slices.Equal(f.lots["POST"], []int{3, 1}) {
		t.Fatalf("lots = %v", f.lots)
	}

	// Một người không xác thực được thì không đọc dữ liệu của ai.
	clear(f.lots)
	f.errors["1"] = []string{"USER_BANNED"}
	results := c.VerifyPlayers(t.Context(), tokens, "game")
	if !errors.Is(results[1].Err, ErrUserBanned) || ErrorCode(results[0].Err) != codeNotProcessed || len(f.lots["GET"]) != 0 {
		t.Fatalf("unexpected results: %v, lots %v", results[1].Err, f.lots)
	}

	// Không phần tử nào được xử lý thì dừng.
	clear(f.lots)
	f.limit = 0
	for _, r := range c.VerifyPlayers(t.Context(), tokens, "game") {
		if ErrorCode(r.Err) != codeBatchLimit {
			t.Fatalf("unexpected error: %v", r.Err)
		}
	}
	if len(f.lots["POST"]) != 1 {
		t.Fatalf("lots = %v", f.lots)
	}
}

// Token của người khác không được tính là của người được mong đợi.
func TestVerifyPlayersIdentityMismatch(t *testing.T) {
	f, c := newFake(t, maxBatch)
	f.reverse = true
	_, tokens := players(3)
	tokens[1].AccessToken = "t9"
	results := c.VerifyPlayers(t.Context(), tokens, "game")
	if ErrorCode(results[1].Err) != codeIdentityMismatch || ErrorCode(results[0].Err) != codeNotProcessed || len(f.lots["GET"]) != 0 {
		t.Fatalf("unexpected results: %v, lots %v", results[1].Err, f.lots)
	}
}

func TestSaveUserData(t *testing.T) {
	f, c := newFake(t, 8)
	f.reverse = true
	ids, _ := players(10)
	updates := make([]UserDataUpdate, len(ids))
	for i, id := range ids {
		updates[i] = UserDataUpdate{UserID: id, UserData: json.RawMessage(`{}`), Version: 1}
	}
	f.errors["1"] = []string{"DATA_CONFLICT"}
	f.errors["9"] = []string{"INTERNAL_ERROR"}
	errs := c.SaveUserData(t.Context(), "game", updates)
	for i, err := range errs {
		want := map[int]string{1: "DATA_CONFLICT", 9: "INTERNAL_ERROR"}[i]
		if (err == nil) != (want == "") || (err != nil && ErrorCode(err) != want) {
			t.Fatalf("update %d: %v", i, err)
		}
	}
	// Chỉ phần vượt giới hạn lô được gửi lại, lỗi khác bị bỏ.
	if !slices.Equal(f.lots["PUT"], []int{10, 2}) || len(f.saved) != 8 {
		t.Fatalf("lots = %v, saved %v", f.lots, f.saved)
	}
}

func TestSaveUserDataSplitsBySize(t *testing.T) {
	f, c := newFake(t, maxBatch)
	big := json.RawMessage(`{"v":"` + strings.Repeat("a", 2<<20) + `"}`)
	updates := make([]UserDataUpdate, 20)
	for i := range updates {
		updates[i] = UserDataUpdate{UserID: fmt.Sprint(i), UserData: big}
	}
	for _, err := range c.SaveUserData(t.Context(), "game", updates) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(f.lots["PUT"], []int{19, 1}) {
		t.Fatalf("lots = %v", f.lots)
	}
}

func TestSaveOneUser(t *testing.T) {
	c := newTestClient(t, 0, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" || r.URL.Path != "/internal/users/p/data/game" {
			t.Error("incorrect save request")
		}
		write(t, w, 409, `{"success":false,"error_code":"DATA_CONFLICT","error_message":"","data":{"user_data":{},"version":4}}`)
	})
	errs := c.SaveUserData(t.Context(), "game", []UserDataUpdate{{UserID: "p", UserData: json.RawMessage(`{}`)}})
	if len(errs) != 1 || ErrorCode(errs[0]) != "DATA_CONFLICT" {
		t.Fatalf("errors = %v", errs)
	}
}
