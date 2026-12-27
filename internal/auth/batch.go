package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
)

const (
	batchAuthPath = HTTPAuthPath + "/batch"
	batchDataPath = "/internal/data/"

	// maxBatch là số người chơi user_service xử lý trong một lô.
	maxBatch = 20
	// maxBatchBody là giới hạn body ghi nhiều của user_service.
	maxBatchBody = 40 << 20

	codeBatchLimit = "BATCH_LIMIT_EXCEEDED"
	// codeNotProcessed đánh dấu người chơi bị bỏ lại vì người khác hoặc lô trước đã lỗi.
	codeNotProcessed = "NOT_PROCESSED"
	// codeIdentityMismatch: access token không ra người chơi được mong đợi.
	codeIdentityMismatch = "IDENTITY_MISMATCH"
)

// UserDataUpdate là user_data mới của một người chơi. Version là version đã đọc đầu trận.
type UserDataUpdate struct {
	UserID   string          `json:"user_id"`
	UserData json.RawMessage `json:"user_data"`
	Version  int64           `json:"version"`
}

// UserDataWriter ghi user_data sang user_service.
type UserDataWriter interface {
	// SaveUserData trả lỗi của từng người theo thứ tự updates, nil là đã ghi.
	SaveUserData(ctx context.Context, gameCode string, updates []UserDataUpdate) []error
}

// batchItem là kết quả một phần tử của API nhiều.
type batchItem struct {
	UserID       string          `json:"user_id"`
	Success      *bool           `json:"success"`
	ErrorCode    string          `json:"error_code"`
	ErrorMessage string          `json:"error_message"`
	Data         json.RawMessage `json:"data"`
}

// batchRun mô tả cách chạy một API nhiều.
type batchRun struct {
	// send gửi một lô và trả đúng len(lot) kết quả.
	send func(lot []int) ([]batchItem, error)
	// done nhận kết quả cuối cùng của từng phần tử, đúng một lần.
	done func(i int, item batchItem, err error)
	// fits cho biết lô còn nhận thêm được phần tử i; nil là chỉ giới hạn theo số lượng.
	fits func(lot []int, i int) bool
	// read là thao tác đọc: thử lại INTERNAL_ERROR một lần và dừng khi một lô lỗi.
	// Ghi thì không thử lại, lô lỗi bị bỏ và các lô sau vẫn gửi.
	read bool
}

// run xử lý n phần tử theo từng lô. Phần tử nhận BATCH_LIMIT_EXCEEDED được gửi lại ở lô sau.
func (b batchRun) run(n int) {
	queue := make([]int, n)
	for i := range queue {
		queue[i] = i
	}
	retried := make(map[int]bool)
	fail := func(indexes []int, err error) {
		for _, i := range indexes {
			b.done(i, batchItem{}, err)
		}
	}
	for len(queue) > 0 {
		size := 1
		for size < len(queue) && size < maxBatch && (b.fits == nil || b.fits(queue[:size], queue[size])) {
			size++
		}
		lot := queue[:size:size]
		queue = queue[size:]

		items, err := b.send(lot)
		if err != nil {
			fail(lot, err)
			if b.read {
				fail(queue, newServiceError(codeNotProcessed))
				return
			}
			continue
		}
		var again []int
		progressed := false
		for k, i := range lot {
			item := items[k]
			if item.ErrorCode == codeBatchLimit {
				again = append(again, i)
				continue
			}
			progressed = true
			if b.read && item.ErrorCode == httpx.CodeInternalError && !retried[i] {
				retried[i] = true
				again = append(again, i)
				continue
			}
			b.done(i, item, nil)
		}
		// Lô không xử lý được phần tử nào thì gửi lại sẽ lặp vô hạn.
		if !progressed {
			fail(append(again, queue...), newServiceError(codeBatchLimit))
			return
		}
		queue = append(again, queue...)
	}
}

// batchCall gửi một lô và kiểm tra số kết quả cùng khung của từng phần tử.
func (c *HTTPUserAuthClient) batchCall(ctx context.Context, method, path string, body []byte, n int) ([]batchItem, error) {
	data, err := c.call(ctx, method, path, body, c.maxBytes*n, "")
	if err != nil {
		return nil, err
	}
	var items []batchItem
	if json.Unmarshal(data, &items) != nil || len(items) != n {
		return nil, ErrAuthUnavailable
	}
	for _, item := range items {
		if item.Success == nil || *item.Success != (item.ErrorCode == "") {
			return nil, ErrAuthUnavailable
		}
	}
	return items, nil
}

// alignByUserID xếp kết quả đọc/ghi theo thứ tự đã gửi dựa vào user_id,
// không phụ thuộc thứ tự user_service trả về. Thiếu người nào thì bỏ cả lô.
func alignByUserID(items []batchItem, userID func(k int) string) ([]batchItem, error) {
	byID := make(map[string]batchItem, len(items))
	for _, item := range items {
		byID[strings.ToLower(item.UserID)] = item
	}
	out := make([]batchItem, len(items))
	for k := range out {
		item, ok := byID[strings.ToLower(userID(k))]
		if !ok {
			return nil, ErrAuthUnavailable
		}
		out[k] = item
	}
	return out, nil
}

// alignAuthByUserID xếp kết quả xác thực theo người chơi được mong đợi của từng token.
// Chỉ phần tử thành công có user_id, phần tử lỗi không cho biết thuộc token nào. Vì vậy mọi
// token không khớp được nhận chung một lỗi: ưu tiên lỗi từ chối, rồi INTERNAL_ERROR, cuối
// cùng BATCH_LIMIT_EXCEEDED để chỉ gửi lại khi không token nào bị từ chối.
func alignAuthByUserID(items []batchItem, userID func(k int) string) ([]batchItem, error) {
	rank := func(code string) int {
		switch code {
		case codeBatchLimit:
			return 1
		case httpx.CodeInternalError:
			return 2
		default:
			return 3
		}
	}
	succeeded := make(map[string][]batchItem, len(items))
	unmatched := batchItem{ErrorCode: codeIdentityMismatch}
	best := 0
	for _, item := range items {
		if item.ErrorCode != "" {
			if r := rank(item.ErrorCode); r > best {
				best, unmatched = r, item
			}
			continue
		}
		id, err := decodeUserID(item.Data)
		if err != nil {
			return nil, err
		}
		id = strings.ToLower(id)
		succeeded[id] = append(succeeded[id], item)
	}
	out := make([]batchItem, len(items))
	for k := range out {
		id := strings.ToLower(userID(k))
		if found := succeeded[id]; len(found) > 0 {
			out[k], succeeded[id] = found[0], found[1:]
			continue
		}
		out[k] = unmatched
	}
	return out, nil
}

// unique gộp các khóa trùng: keys là danh sách không lặp, at[i] là vị trí của in[i] trong keys.
func unique(in []string) (keys []string, at []int) {
	seen := make(map[string]int, len(in))
	at = make([]int, len(in))
	for i, key := range in {
		k, ok := seen[key]
		if !ok {
			k = len(keys)
			seen[key] = k
			keys = append(keys, key)
		}
		at[i] = k
	}
	return keys, at
}

// VerifyPlayers xác thực rồi đọc user_data. Một người không xác thực được thì không đọc
// dữ liệu của ai, người còn lại nhận NOT_PROCESSED.
func (c *HTTPUserAuthClient) VerifyPlayers(ctx context.Context, players []PlayerToken, gameCode string) []PlayerResult {
	accessTokens := make([]string, len(players))
	for i, p := range players {
		accessTokens[i] = p.AccessToken
	}
	tokens, at := unique(accessTokens)
	expected := make([]string, len(tokens))
	for i, k := range at {
		expected[k] = players[i].UserID
	}
	results := make([]PlayerResult, len(tokens))
	if len(tokens) == 1 {
		results[0].PlayerInfo, results[0].Err = c.VerifyPlayer(ctx, tokens[0], gameCode, true)
	} else {
		c.authenticateBatch(ctx, tokens, expected, gameCode, results)
		c.readBatch(ctx, gameCode, results)
	}
	out := make([]PlayerResult, len(players))
	for i, k := range at {
		out[i] = results[k]
	}
	return out
}

func (c *HTTPUserAuthClient) authenticateBatch(ctx context.Context, tokens, expected []string, gameCode string, results []PlayerResult) {
	batchRun{
		read: true,
		send: func(lot []int) ([]batchItem, error) {
			list := make([]string, len(lot))
			for k, i := range lot {
				list[k] = tokens[i]
			}
			body, err := json.Marshal(struct {
				GameCode     string   `json:"game_code"`
				AccessTokens []string `json:"access_tokens"`
			}{gameCode, list})
			if err != nil {
				return nil, fmt.Errorf("%w: encode request", ErrAuthUnavailable)
			}
			items, err := c.batchCall(ctx, http.MethodPost, batchAuthPath, body, len(lot))
			if err != nil {
				return nil, err
			}
			return alignAuthByUserID(items, func(k int) string { return expected[lot[k]] })
		},
		done: func(i int, item batchItem, err error) {
			switch {
			case err != nil:
				results[i].Err = err
			case item.ErrorCode != "":
				results[i].Err = c.playerError(item.ErrorCode, item.ErrorMessage, tokens[i])
			default:
				results[i].UserID, results[i].Err = decodeUserID(item.Data)
			}
		},
	}.run(len(tokens))
}

func (c *HTTPUserAuthClient) readBatch(ctx context.Context, gameCode string, results []PlayerResult) {
	failed := false
	userIDs := make([]string, len(results))
	for i, r := range results {
		failed = failed || r.Err != nil
		userIDs[i] = r.UserID
	}
	if failed {
		for i := range results {
			if results[i].Err == nil {
				results[i] = PlayerResult{Err: newServiceError(codeNotProcessed)}
			}
		}
		return
	}
	// Hai phiên có thể cùng một người chơi.
	ids, at := unique(userIDs)
	read := make([]PlayerResult, len(ids))
	batchRun{
		read: true,
		send: func(lot []int) ([]batchItem, error) {
			list := make([]string, len(lot))
			for k, i := range lot {
				list[k] = ids[i]
			}
			path := batchDataPath + url.PathEscape(gameCode) + "?" + url.Values{"user_ids": {strings.Join(list, ",")}}.Encode()
			items, err := c.batchCall(ctx, http.MethodGet, path, nil, len(lot))
			if err != nil {
				return nil, err
			}
			return alignByUserID(items, func(k int) string { return list[k] })
		},
		done: func(i int, item batchItem, err error) {
			switch {
			case err != nil:
				read[i].Err = err
			case item.ErrorCode != "":
				read[i].Err = newServiceError(item.ErrorCode)
			default:
				read[i].PlayerInfo, read[i].Err = decodeSnapshot(item.Data)
			}
			read[i].UserID = ids[i]
		},
	}.run(len(ids))
	for i, k := range at {
		results[i] = read[k]
	}
}

// SaveUserData ghi user_data, một người dùng API đơn, nhiều người dùng API nhiều.
func (c *HTTPUserAuthClient) SaveUserData(ctx context.Context, gameCode string, updates []UserDataUpdate) []error {
	userIDs := make([]string, len(updates))
	for i, u := range updates {
		userIDs[i] = u.UserID
	}
	ids, at := unique(userIDs)
	items := make([]UserDataUpdate, len(ids))
	for i := len(updates) - 1; i >= 0; i-- {
		items[at[i]] = updates[i]
	}
	errs := make([]error, len(items))
	if len(items) == 1 {
		errs[0] = c.saveOne(ctx, gameCode, items[0])
	} else if len(items) > 1 {
		c.saveBatch(ctx, gameCode, items, errs)
	}
	out := make([]error, len(updates))
	for i, k := range at {
		out[i] = errs[k]
	}
	return out
}

func (c *HTTPUserAuthClient) saveOne(ctx context.Context, gameCode string, u UserDataUpdate) error {
	body, err := json.Marshal(struct {
		UserData json.RawMessage `json:"user_data"`
		Version  int64           `json:"version"`
	}{u.UserData, u.Version})
	if err != nil {
		return fmt.Errorf("%w: encode request", ErrAuthUnavailable)
	}
	// Phản hồi lỗi version kèm bản hiện tại nên cũng cần giới hạn như đọc.
	_, err = c.call(ctx, http.MethodPut, userDataPath(u.UserID, gameCode), body, c.maxBytes, "")
	return err
}

func (c *HTTPUserAuthClient) saveBatch(ctx context.Context, gameCode string, items []UserDataUpdate, errs []error) {
	encoded := make([]json.RawMessage, len(items))
	var valid []int
	for i, item := range items {
		raw, err := json.Marshal(item)
		if err != nil {
			errs[i] = fmt.Errorf("%w: encode request", ErrAuthUnavailable)
			continue
		}
		encoded[i] = raw
		valid = append(valid, i)
	}
	// Chừa chỗ cho khung {"items":[...]} và dấu phẩy.
	const overhead = 1 << 10
	batchRun{
		fits: func(lot []int, next int) bool {
			total := overhead + len(encoded[valid[next]])
			for _, i := range lot {
				total += len(encoded[valid[i]])
			}
			return total <= maxBatchBody
		},
		send: func(lot []int) ([]batchItem, error) {
			list := make([]json.RawMessage, len(lot))
			for k, i := range lot {
				list[k] = encoded[valid[i]]
			}
			body, err := json.Marshal(struct {
				Items []json.RawMessage `json:"items"`
			}{list})
			if err != nil {
				return nil, fmt.Errorf("%w: encode request", ErrAuthUnavailable)
			}
			results, err := c.batchCall(ctx, http.MethodPut, batchDataPath+url.PathEscape(gameCode), body, len(lot))
			if err != nil {
				return nil, err
			}
			return alignByUserID(results, func(k int) string { return items[valid[lot[k]]].UserID })
		},
		done: func(i int, item batchItem, err error) {
			switch {
			case err != nil:
				errs[valid[i]] = err
			case item.ErrorCode != "":
				errs[valid[i]] = newServiceError(item.ErrorCode)
			}
		},
	}.run(len(valid))
}
