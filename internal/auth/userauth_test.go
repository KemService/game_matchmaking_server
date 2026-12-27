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

	"github.com/KemNetServices/game_matchmaking_server/internal/config"
)

const (
	authPath        = "/internal/users/authenticate"
	statusPath      = "/internal/users/status"
	batchStatusPath = "/internal/users/status/batch"
	dataPath        = "/internal/users/data"
	batchDataPath   = "/internal/users/data/batch"
)

func testURLs(base string) config.UserServiceURLs {
	return config.UserServiceURLs{
		Authenticate: base + authPath,
		Status:       base + statusPath,
		BatchStatus:  base + batchStatusPath,
		Data:         base + dataPath,
		BatchData:    base + batchDataPath,
		Healthz:      base + "/healthz",
	}
}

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
	c, err := NewHTTPUserAuthClient(testURLs(srv.URL), 5*time.Second, "key", limit)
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
		{"valid", 200, ok(`{"user_id":"p","session_id":"s"}`), nil, ""},
		{"missing ID", 200, ok(`{"session_id":"s"}`), ErrAuthUnavailable, "SERVICE_UNAVAILABLE"},
		{"missing session", 200, ok(`{"user_id":"p"}`), ErrAuthUnavailable, "SERVICE_UNAVAILABLE"},
		{"old", 200, `{"valid":true,"user_id":"p"}`, ErrAuthUnavailable, "SERVICE_UNAVAILABLE"},
		{"invalid", 403, failed("INVALID_TOKEN"), ErrInvalidToken, "INVALID_TOKEN"},
		{"banned", 403, failed("USER_BANNED"), ErrUserBanned, "USER_BANNED"},
		{"service", 401, failed("UNAUTHORIZED"), ErrAuthUnavailable, "UNAUTHORIZED"},
		{"mismatch", 200, failed("INVALID_TOKEN"), ErrAuthUnavailable, "SERVICE_UNAVAILABLE"},
		{"success with code", 200, `{"success":true,"error_code":"OK","error_message":"","data":{"user_id":"p","session_id":"s"}}`, ErrAuthUnavailable, "SERVICE_UNAVAILABLE"},
		{"bad JSON", 500, `{`, ErrAuthUnavailable, "SERVICE_UNAVAILABLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, 0, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				// Không gửi game_code: chỉ còn access_token.
				if r.Method != "POST" || r.URL.Path != authPath || r.Header.Get("Authorization") != "Bearer key" ||
					json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 || body["access_token"] != "player" {
					t.Error("incorrect auth request")
				}
				write(t, w, tc.status, tc.body)
			})
			player, err := c.Authenticate(t.Context(), "player")
			if !errors.Is(err, tc.want) || (err != nil && ErrorCode(err) != tc.code) {
				t.Fatalf("unexpected error: %v", err)
			}
			if err == nil && player != (Identity{"p", "s"}) {
				t.Error("incorrect identity")
			}
		})
	}
}

func TestCheckStatus(t *testing.T) {
	var status int
	var body string
	c := newTestClient(t, 0, func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if r.Method != "POST" || r.URL.Path != statusPath || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer key" ||
			json.NewDecoder(r.Body).Decode(&req) != nil || len(req) != 4 || req["user_id"] != "p" || req["session_id"] != "s" ||
			req["game_code"] != "game" || req["read_user_data"] != true {
			t.Error("incorrect status request")
		}
		write(t, w, status, body)
	})
	check := func() (PlayerInfo, error) { return c.CheckStatus(t.Context(), Identity{"p", "s"}, "game") }

	status, body = 200, ok(`{"user_id":"p","session_id":"s","user_data":{"mmr":42},"user_data_version":0}`)
	info, err := check()
	if err != nil || info.UserID != "p" || MMRFromUserData(info.UserData) != 42 || info.DataVersion == nil || *info.DataVersion != 0 {
		t.Fatalf("unexpected result: %v", err)
	}
	for _, bad := range []string{`{"user_data":{}}`, `{"user_data_version":1}`, `{"user_data":[],"user_data_version":1}`} {
		body = ok(bad)
		if _, err := check(); !errors.Is(err, ErrAuthUnavailable) {
			t.Fatalf("%s accepted", bad)
		}
	}
	for _, tc := range []struct {
		status int
		code   string
		want   error
	}{
		{403, "INVALID_TOKEN", ErrInvalidToken},
		{403, "USER_BANNED", ErrUserBanned},
		{403, "ACCOUNT_ARCHIVED", ErrAccountRemoved},
		{404, "NOT_FOUND", ErrAccountRemoved},
		{403, "GAME_DISABLED", ErrGameDisabled},
		{500, "INTERNAL_ERROR", ErrAuthUnavailable},
	} {
		status, body = tc.status, failed(tc.code)
		if _, err := check(); !errors.Is(err, tc.want) || ErrorCode(err) != tc.code {
			t.Fatalf("%s: %v", tc.code, err)
		}
	}
}

func TestResponseLimit(t *testing.T) {
	large := ok(`{"user_data":{"v":"` + strings.Repeat("a", 1<<20) + `"},"user_data_version":3}`)
	handler := func(w http.ResponseWriter, _ *http.Request) { write(t, w, 200, large) }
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
			info, err := newTestClient(t, tc.limit, handler).CheckStatus(t.Context(), Identity{"p", "s"}, "game")
			if !errors.Is(err, tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
			if err == nil && len(info.UserData) < 1<<20 {
				t.Error("incorrect data")
			}
		})
	}
}

// fakeAccounts giả lập API nhiều: người chơi "<id>" có phiên "s<id>".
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
		GameCode string `json:"game_code"`
		Items    []struct {
			UserID    string `json:"user_id"`
			SessionID string `json:"session_id"`
		} `json:"items"`
		ReadUserData bool `json:"read_user_data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		f.t.Error(err)
	}
	kind := r.Method
	if kind == "POST" && (r.URL.Path != batchStatusPath || req.GameCode != "game" || !req.ReadUserData) {
		f.t.Error("incorrect batch status request")
	}
	if kind == "PUT" && (r.URL.Path != batchDataPath || req.GameCode != "game") {
		f.t.Error("incorrect batch save request")
	}
	f.lots[kind] = append(f.lots[kind], len(req.Items))
	items := make([]map[string]any, 0, len(req.Items))
	for i, sent := range req.Items {
		id := sent.UserID
		var item map[string]any
		switch {
		case i >= f.limit:
			item = map[string]any{"user_id": id, "success": false, "error_code": codeBatchLimit, "error_message": "", "data": nil}
		case kind == "POST":
			item = f.item(id, `{"user_data":{"id":"`+id+`"},"user_data_version":2}`)
		default:
			item = f.item(id, `{"user_data":{},"version":2}`)
			if item["success"] == true {
				f.saved = append(f.saved, id)
			}
		}
		if kind == "POST" {
			item["session_id"] = sent.SessionID
		}
		items = append(items, item)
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

func players(n int) (ids []string, identities []Identity) {
	for i := range n {
		ids = append(ids, fmt.Sprint(i))
		identities = append(identities, Identity{UserID: ids[i], SessionID: "s" + ids[i]})
	}
	return ids, identities
}

func newFake(t *testing.T, limit int) (*fakeAccounts, *HTTPUserAuthClient) {
	f := &fakeAccounts{t: t, limit: limit, errors: map[string][]string{}, lots: map[string][]int{}}
	return f, newTestClient(t, 0, f.ServeHTTP)
}

func TestCheckStatusesBatch(t *testing.T) {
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
		ids, identities := players(21)
		// Người trùng chỉ gửi một lần.
		results := c.CheckStatuses(t.Context(), append(identities, identities[0]), "game")
		for i, id := range append(ids, "0") {
			r := results[i]
			if r.Err != nil || r.UserID != id || string(r.UserData) != `{"id":"`+id+`"}` || r.DataVersion == nil || *r.DataVersion != 2 {
				t.Fatalf("player %d: %v", i, r.Err)
			}
		}
		if !slices.Equal(f.lots["POST"], tc.lots) {
			t.Fatalf("lots = %v", f.lots)
		}
	}
}

func TestCheckStatusesErrors(t *testing.T) {
	f, c := newFake(t, maxBatch)
	_, identities := players(4)

	// INTERNAL_ERROR được thử lại một lần.
	f.errors["1"] = []string{"INTERNAL_ERROR"}
	for _, r := range c.CheckStatuses(t.Context(), identities, "game") {
		if r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	if !slices.Equal(f.lots["POST"], []int{4, 1}) {
		t.Fatalf("lots = %v", f.lots)
	}

	// Lỗi của một người không ảnh hưởng người khác.
	f.errors["0"] = []string{"USER_BANNED"}
	f.errors["1"] = []string{"INVALID_TOKEN"}
	f.errors["2"] = []string{"ACCOUNT_ARCHIVED"}
	results := c.CheckStatuses(t.Context(), identities, "game")
	for i, want := range []error{ErrUserBanned, ErrInvalidToken, ErrAccountRemoved, nil} {
		if !errors.Is(results[i].Err, want) || results[i].UserID != identities[i].UserID {
			t.Fatalf("player %d: %v", i, results[i].Err)
		}
	}

	// Không phần tử nào được xử lý thì dừng.
	clear(f.lots)
	f.limit = 0
	for _, r := range c.CheckStatuses(t.Context(), identities, "game") {
		if ErrorCode(r.Err) != codeBatchLimit {
			t.Fatalf("unexpected error: %v", r.Err)
		}
	}
	if len(f.lots["POST"]) != 1 {
		t.Fatalf("lots = %v", f.lots)
	}
}

// Sai game_code không được coi là người chơi đã bị xóa.
func TestCheckStatusesRequestError(t *testing.T) {
	for code, want := range map[string]error{"NOT_FOUND": ErrAuthUnavailable, "GAME_DISABLED": ErrGameDisabled} {
		c := newTestClient(t, 0, func(w http.ResponseWriter, _ *http.Request) { write(t, w, 404, failed(code)) })
		_, identities := players(2)
		for _, r := range c.CheckStatuses(t.Context(), identities, "game") {
			if !errors.Is(r.Err, want) || errors.Is(r.Err, ErrAccountRemoved) {
				t.Fatalf("%s: %v", code, r.Err)
			}
		}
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
		var req map[string]any
		if r.Method != "PUT" || r.URL.Path != dataPath || json.NewDecoder(r.Body).Decode(&req) != nil ||
			req["user_id"] != "p" || req["game_code"] != "game" || req["version"] != float64(0) {
			t.Error("incorrect save request")
		}
		write(t, w, 409, `{"success":false,"error_code":"DATA_CONFLICT","error_message":"","data":{"user_data":{},"version":4}}`)
	})
	errs := c.SaveUserData(t.Context(), "game", []UserDataUpdate{{UserID: "p", UserData: json.RawMessage(`{}`)}})
	if len(errs) != 1 || ErrorCode(errs[0]) != "DATA_CONFLICT" {
		t.Fatalf("errors = %v", errs)
	}
}

func TestInvalidServiceURL(t *testing.T) {
	for _, bad := range []string{"", "host/path", "ftp://host", "http://user@host", "http://host?a=1", "http://host#x"} {
		urls := testURLs("http://host")
		urls.Data = bad
		if _, err := NewHTTPUserAuthClient(urls, 0, "key", 0); err == nil || !strings.HasPrefix(err.Error(), "USER_SERVICE_DATA_URL ") {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}
