package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
)

const (
	// maxBatch là số người chơi user_service xử lý trong một lô.
	maxBatch = 20
	// maxBatchBody là giới hạn body ghi nhiều của user_service.
	maxBatchBody = 40 << 20

	codeBatchLimit = "BATCH_LIMIT_EXCEEDED"
	// codeNotProcessed đánh dấu người chơi bị bỏ lại vì người khác hoặc lô trước đã lỗi.
	codeNotProcessed    = "NOT_PROCESSED"
	codeAccountArchived = "ACCOUNT_ARCHIVED"
	codeNotFound        = "NOT_FOUND"
	codeGameDisabled    = "GAME_DISABLED"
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
	SessionID    string          `json:"session_id"`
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
func (c *HTTPUserAuthClient) batchCall(ctx context.Context, method, target string, body []byte, n int) ([]batchItem, error) {
	data, err := c.call(ctx, method, target, body, c.maxBytes*n, "")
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

// align xếp kết quả theo thứ tự đã gửi dựa vào khóa của từng phần tử,
// không phụ thuộc thứ tự user_service trả về. Thiếu người nào thì bỏ cả lô.
func align(items []batchItem, key func(batchItem) string, want func(k int) string) ([]batchItem, error) {
	byKey := make(map[string]batchItem, len(items))
	for _, item := range items {
		byKey[strings.ToLower(key(item))] = item
	}
	out := make([]batchItem, len(items))
	for k := range out {
		item, ok := byKey[strings.ToLower(want(k))]
		if !ok {
			return nil, ErrAuthUnavailable
		}
		out[k] = item
	}
	return out, nil
}

func itemUserID(item batchItem) string { return item.UserID }

func statusKey(userID, sessionID string) string { return userID + "/" + sessionID }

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

// CheckStatuses kiểm tra nhiều người, một người dùng API đơn, nhiều người dùng API nhiều.
func (c *HTTPUserAuthClient) CheckStatuses(ctx context.Context, players []Identity, gameCode string) []PlayerResult {
	keys := make([]string, len(players))
	for i, p := range players {
		keys[i] = statusKey(p.UserID, p.SessionID)
	}
	uniqueKeys, at := unique(keys)
	items := make([]Identity, len(uniqueKeys))
	for i, k := range at {
		items[k] = players[i]
	}
	results := make([]PlayerResult, len(items))
	if len(items) == 1 {
		results[0].PlayerInfo, results[0].Err = c.CheckStatus(ctx, items[0], gameCode)
		results[0].UserID = items[0].UserID
	} else if len(items) > 1 {
		c.statusBatch(ctx, gameCode, items, results)
	}
	out := make([]PlayerResult, len(players))
	for i, k := range at {
		out[i] = results[k]
	}
	return out
}

func (c *HTTPUserAuthClient) statusBatch(ctx context.Context, gameCode string, players []Identity, results []PlayerResult) {
	type statusItem struct {
		UserID    string `json:"user_id"`
		SessionID string `json:"session_id"`
	}
	batchRun{
		read: true,
		send: func(lot []int) ([]batchItem, error) {
			list := make([]statusItem, len(lot))
			for k, i := range lot {
				list[k] = statusItem{players[i].UserID, players[i].SessionID}
			}
			body, err := json.Marshal(struct {
				GameCode     string       `json:"game_code"`
				Items        []statusItem `json:"items"`
				ReadUserData bool         `json:"read_user_data"`
			}{gameCode, list, true})
			if err != nil {
				return nil, fmt.Errorf("%w: encode request", ErrAuthUnavailable)
			}
			items, err := c.batchCall(ctx, http.MethodPost, c.urls.BatchStatus, body, len(lot))
			if err != nil {
				// NOT_FOUND cho cả request là sai game_code, không phải lỗi của người chơi.
				if ErrorCode(err) == codeGameDisabled {
					return nil, statusError(err)
				}
				return nil, err
			}
			return align(items,
				func(item batchItem) string { return statusKey(item.UserID, item.SessionID) },
				func(k int) string { return statusKey(list[k].UserID, list[k].SessionID) })
		},
		done: func(i int, item batchItem, err error) {
			switch {
			case err != nil:
				results[i].Err = err
			case item.ErrorCode != "":
				results[i].Err = statusError(c.playerError(item.ErrorCode, item.ErrorMessage, ""))
			default:
				results[i].PlayerInfo, results[i].Err = decodeStatus(item.Data)
			}
			results[i].UserID = players[i].UserID
		},
	}.run(len(players))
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
		UserID   string          `json:"user_id"`
		GameCode string          `json:"game_code"`
		UserData json.RawMessage `json:"user_data"`
		Version  int64           `json:"version"`
	}{u.UserID, gameCode, u.UserData, u.Version})
	if err != nil {
		return fmt.Errorf("%w: encode request", ErrAuthUnavailable)
	}
	// Phản hồi lỗi version kèm bản hiện tại nên cũng cần giới hạn như đọc.
	_, err = c.call(ctx, http.MethodPut, c.urls.Data, body, c.maxBytes, "")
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
	// Chừa chỗ cho khung {"game_code":...,"items":[...]} và dấu phẩy.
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
				GameCode string            `json:"game_code"`
				Items    []json.RawMessage `json:"items"`
			}{gameCode, list})
			if err != nil {
				return nil, fmt.Errorf("%w: encode request", ErrAuthUnavailable)
			}
			results, err := c.batchCall(ctx, http.MethodPut, c.urls.BatchData, body, len(lot))
			if err != nil {
				return nil, err
			}
			return align(results, itemUserID, func(k int) string { return items[valid[lot[k]]].UserID })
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
