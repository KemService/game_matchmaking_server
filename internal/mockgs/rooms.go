package mockgs

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"
)

const (
	defaultTokenTTL = 60
	roomCloseGrace  = 30 * time.Second
	maxBodyBytes    = 1 << 20
	tokenPrefixLen  = 6
)

type joinToken struct {
	token     string
	matchID   string
	userID    string
	team      int
	expiresAt time.Time
	used      bool
}

type room struct {
	matchID   string
	createdAt time.Time
	ttl       time.Duration
	closed    bool
	joined    bool
	tokens    []*joinToken
}

type allocateResult struct {
	status int
	body   map[string]any
}

// Store giữ phòng và join_token trong RAM.
type Store struct {
	mu       sync.Mutex
	maxRooms int
	now      func() time.Time
	rooms    map[string]*room
	order    []string
	tokens   map[string]*joinToken
	results  map[string]allocateResult
}

func newStore(maxRooms int, now func() time.Time) *Store {
	return &Store{
		maxRooms: maxRooms,
		now:      now,
		rooms:    make(map[string]*room),
		tokens:   make(map[string]*joinToken),
		results:  make(map[string]allocateResult),
	}
}

type allocatePlayer struct {
	UserID    string `json:"user_id"`
	Team      int    `json:"team"`
	JoinToken string `json:"join_token"`
	IsBot     bool   `json:"is_bot"`
}

type allocateRequest struct {
	MatchID         string           `json:"match_id"`
	Players         []allocatePlayer `json:"players"`
	TokenTTLSeconds *int             `json:"token_ttl_seconds"`
}

func (st *Store) currentRoomsLocked() int {
	n := 0
	for _, r := range st.rooms {
		if !r.closed {
			n++
		}
	}
	return n
}

// CurrentRooms trả về số phòng đang mở.
func (st *Store) CurrentRooms() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.currentRoomsLocked()
}

func (st *Store) allocate(req allocateRequest, clientHost string, clientPort int) allocateResult {
	st.mu.Lock()
	defer st.mu.Unlock()

	if prev, ok := st.results[req.MatchID]; ok {
		return prev
	}

	if st.currentRoomsLocked() >= st.maxRooms {
		res := allocateResult{
			status: http.StatusConflict,
			body:   map[string]any{"accepted": false, "reason": "server_full"},
		}
		st.results[req.MatchID] = res
		return res
	}

	ttlSec := defaultTokenTTL
	if req.TokenTTLSeconds != nil && *req.TokenTTLSeconds > 0 {
		ttlSec = *req.TokenTTLSeconds
	}
	ttl := time.Duration(ttlSec) * time.Second
	now := st.now()
	r := &room{matchID: req.MatchID, createdAt: now, ttl: ttl}
	for _, p := range req.Players {
		if p.IsBot || p.JoinToken == "" {
			continue
		}
		tok := &joinToken{
			token:     p.JoinToken,
			matchID:   req.MatchID,
			userID:    p.UserID,
			team:      p.Team,
			expiresAt: now.Add(ttl),
		}
		r.tokens = append(r.tokens, tok)
		st.tokens[p.JoinToken] = tok
	}
	st.rooms[req.MatchID] = r
	st.order = append(st.order, req.MatchID)

	res := allocateResult{
		status: http.StatusOK,
		body: map[string]any{
			"accepted":    true,
			"client_host": clientHost,
			"client_port": clientPort,
		},
	}
	st.results[req.MatchID] = res
	return res
}

type joinOutcome int

const (
	joinOK joinOutcome = iota
	joinNotFound
	joinExpired
	joinUsed
	joinMismatch
)

func (st *Store) join(token, userID string) (*joinToken, joinOutcome) {
	st.mu.Lock()
	defer st.mu.Unlock()

	tok, ok := st.tokens[token]
	if !ok || token == "" {
		return nil, joinNotFound
	}
	if r, exists := st.rooms[tok.matchID]; !exists || r.closed {
		return nil, joinNotFound
	}
	if !st.now().Before(tok.expiresAt) {
		return nil, joinExpired
	}
	if tok.used {
		return nil, joinUsed
	}
	if userID != "" && userID != tok.userID {
		return nil, joinMismatch
	}
	tok.used = true
	if r := st.rooms[tok.matchID]; r != nil {
		r.joined = true
	}
	cp := *tok
	return &cp, joinOK
}

func (st *Store) closeRoom(matchID string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	r, ok := st.rooms[matchID]
	if !ok {
		return false
	}
	st.closeLocked(r)
	return true
}

func (st *Store) closeLocked(r *room) {
	r.closed = true
	for _, tok := range r.tokens {
		if st.tokens[tok.token] == tok {
			delete(st.tokens, tok.token)
		}
	}
}

// Cleanup đóng các phòng chưa có ai vào sau token_ttl_seconds + 30 giây.
// Token hết hạn vẫn được giữ trong phòng đang mở để /join trả TOKEN_EXPIRED.
func (st *Store) Cleanup() {
	st.mu.Lock()
	defer st.mu.Unlock()
	now := st.now()
	for _, r := range st.rooms {
		if r.closed || r.joined {
			continue
		}
		if !now.Before(r.createdAt.Add(r.ttl + roomCloseGrace)) {
			st.closeLocked(r)
		}
	}
}

type tokenView struct {
	JoinToken string `json:"join_token"`
	UserID    string `json:"user_id"`
	Team      int    `json:"team"`
	Used      bool   `json:"used"`
	Expired   bool   `json:"expired"`
	ExpiresAt string `json:"expires_at"`
}

type roomView struct {
	MatchID string      `json:"match_id"`
	Closed  bool        `json:"closed"`
	Tokens  []tokenView `json:"tokens"`
}

func tokenPrefix(token string) string {
	if len(token) <= tokenPrefixLen {
		return token
	}
	return token[:tokenPrefixLen]
}

func (st *Store) list() []roomView {
	st.mu.Lock()
	defer st.mu.Unlock()
	now := st.now()
	ids := append([]string(nil), st.order...)
	sort.SliceStable(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]roomView, 0, len(ids))
	for _, id := range ids {
		r := st.rooms[id]
		view := roomView{MatchID: r.matchID, Closed: r.closed, Tokens: make([]tokenView, 0, len(r.tokens))}
		for _, tok := range r.tokens {
			view.Tokens = append(view.Tokens, tokenView{
				JoinToken: tokenPrefix(tok.token),
				UserID:    tok.userID,
				Team:      tok.team,
				Used:      tok.used,
				Expired:   !now.Before(tok.expiresAt),
				ExpiresAt: tok.expiresAt.UTC().Format(time.RFC3339),
			})
		}
		out = append(out, view)
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		return
	}
}

func (s *Server) handleAllocate(w http.ResponseWriter, r *http.Request) {
	var req allocateRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	if err := dec.Decode(&req); err != nil || req.MatchID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"accepted": false, "reason": "internal_error"})
		return
	}
	res := s.store.allocate(req, s.opts.ClientHost, s.opts.ClientPort)
	s.logger.Info("allocate", "match_id", req.MatchID, "status", res.status, "current_rooms", s.store.CurrentRooms())
	writeJSON(w, res.status, res.body)
}

type joinRequest struct {
	JoinToken string `json:"join_token"`
	UserID    string `json:"user_id"`
}

func (s *Server) handleJoin(w http.ResponseWriter, r *http.Request) {
	var req joinRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "TOKEN_NOT_FOUND"})
		return
	}
	tok, outcome := s.store.join(req.JoinToken, req.UserID)
	switch outcome {
	case joinOK:
		s.logger.Info("player joined", "match_id", tok.matchID, "user_id", tok.userID, "join_token_prefix", tokenPrefix(tok.token))
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"match_id":  tok.matchID,
			"user_id":   tok.userID,
			"team":      tok.team,
			"server_id": s.opts.ServerID,
		})
	case joinExpired:
		writeJSON(w, http.StatusGone, map[string]any{"ok": false, "error": "TOKEN_EXPIRED"})
	case joinUsed:
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "TOKEN_ALREADY_USED"})
	case joinMismatch:
		writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "USER_MISMATCH"})
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "TOKEN_NOT_FOUND"})
	}
}

func (s *Server) handleRooms(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"rooms": s.store.list()})
}

func (s *Server) handleCloseRoom(w http.ResponseWriter, r *http.Request) {
	matchID := r.PathValue("match_id")
	if !s.store.closeRoom(matchID) {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "ROOM_NOT_FOUND"})
		return
	}
	s.logger.Info("room closed", "match_id", matchID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "match_id": matchID})
}

// Cleanup chạy một lượt dọn phòng.
func (s *Server) Cleanup() {
	s.store.Cleanup()
}

// RunCleanup dọn phòng mỗi 10 giây cho tới khi ctx kết thúc.
func (s *Server) RunCleanup(done <-chan struct{}) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			s.Cleanup()
		}
	}
}
