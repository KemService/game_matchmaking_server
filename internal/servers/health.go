// Package servers kiểm tra health của Game Logic Server và quy tắc của health_url, accept_url.
package servers

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
)

const maxHealthBody = 64 << 10

var apiURLPattern = regexp.MustCompile(`^https?://[^/?#@]+(/[^?#]*)?$`)

// ErrURLNotAllowed được trả về khi host của URL nằm ngoài các CIDR cho phép.
var ErrURLNotAllowed = errors.New("URL host is not in REGISTRATION_ALLOWED_CONTROL_CIDRS")

// HealthResult là kết quả kiểm tra còn sống, khớp kiểu HealthResult của API.
type HealthResult struct {
	Unresponsive bool           `json:"-"`
	Metrics      *HealthMetrics `json:"metrics,omitempty"`
	OK           bool           `json:"ok"`
	CheckedAt    time.Time      `json:"checked_at"`
	LatencyMS    int64          `json:"latency_ms"`
	HTTPStatus   *int           `json:"http_status"`
	Error        *string        `json:"error"`
}

type HealthMetrics struct {
	MaxMatches    *uint64 `json:"max_matches,omitempty"`
	MaxPlayers    *uint64 `json:"max_players,omitempty"`
	MaxBots       *uint64 `json:"max_bots,omitempty"`
	ActiveMatches *uint64 `json:"active_matches"`
	PlayerCount   *uint64 `json:"player_count"`
	BotCount      *uint64 `json:"bot_count"`
	Status        string  `json:"status"`
}

// NormalizeAPIURL chuẩn hóa health_url hoặc accept_url để so sánh trùng lặp:
// bỏ dấu "/" cuối và chuyển toàn bộ chuỗi về chữ thường.
func NormalizeAPIURL(raw string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(raw), "/"))
}

// SecretEqual so sánh secret bằng thời gian hằng định, dùng khi service đóng vai trò phía nhận.
func SecretEqual(got, want string) bool {
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// ValidateAPIURL kiểm tra URL đầy đủ của một API: chỉ dùng http hoặc https,
// không có userinfo, query hoặc fragment. Đường dẫn của URL có thể là bất kỳ đường dẫn nào.
func ValidateAPIURL(field, raw string) (*url.URL, error) {
	invalid := field + " must be a full http:// or https:// URL, without userinfo, query or fragment"
	if !apiURLPattern.MatchString(raw) {
		return nil, errors.New(invalid)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New(field + " is not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New(invalid)
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") {
		return nil, errors.New(invalid)
	}
	if u.Hostname() == "" {
		return nil, errors.New(field + " must contain a host")
	}
	return u, nil
}

// ValidateHealthURL kiểm tra health_url.
func ValidateHealthURL(raw string) (*url.URL, error) {
	return ValidateAPIURL("health_url", raw)
}

// ValidateAcceptURL kiểm tra accept_url.
func ValidateAcceptURL(raw string) (*url.URL, error) {
	return ValidateAPIURL("accept_url", raw)
}

func parseCIDRs(cidrs []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		p, err := netip.ParsePrefix(strings.TrimSpace(c))
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q", c)
		}
		out = append(out, p)
	}
	return out, nil
}

func allowed(addr netip.Addr, prefixes []netip.Prefix) bool {
	addr = addr.Unmap()
	for _, p := range prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// ResolveAllowed phân giải host của URL và kiểm tra mọi địa chỉ thuộc CIDR cho phép.
// Danh sách CIDR rỗng cho phép mọi địa chỉ.
func ResolveAllowed(ctx context.Context, u *url.URL, cidrs []string) ([]netip.Addr, error) {
	host := u.Hostname()
	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{ip}
	} else {
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			if errors.Is(err, context.Canceled) {
				return nil, err
			}
			return nil, fmt.Errorf("cannot resolve URL host: %w", ErrUnresponsive)
		}
		addrs = ips
	}
	if len(cidrs) == 0 {
		return addrs, nil
	}
	prefixes, err := parseCIDRs(cidrs)
	if err != nil {
		return nil, err
	}
	for _, addr := range addrs {
		if !allowed(addr, prefixes) {
			return nil, ErrURLNotAllowed
		}
	}
	return addrs, nil
}

// CheckAPIURL kiểm tra định dạng URL đầy đủ và CIDR cho phép.
func CheckAPIURL(ctx context.Context, field, raw string, cidrs []string) error {
	u, err := ValidateAPIURL(field, raw)
	if err != nil {
		return err
	}
	if len(cidrs) == 0 {
		return nil
	}
	_, err = ResolveAllowed(ctx, u, cidrs)
	return err
}

// Checker gọi GET health_url.
type Checker struct {
	secret  string
	timeout time.Duration
	cidrs   []string
}

// NewChecker tạo checker với mã bí mật, timeout HEALTHCHECK_TIMEOUT_MS và CIDR cho phép.
func NewChecker(secret string, timeout time.Duration, cidrs []string) *Checker {
	return &Checker{secret: secret, timeout: timeout, cidrs: cidrs}
}

func strPtr(s string) *string { return &s }

func (c *Checker) pinnedClient(ctx context.Context, u *url.URL) (*http.Client, error) {
	addrs, err := ResolveAllowed(ctx, u, c.cidrs)
	if err != nil {
		return nil, err
	}
	pinned := addrs[0].Unmap().String()
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	dialAddr := net.JoinHostPort(pinned, port)
	dialer := &net.Dialer{Timeout: c.timeout}

	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, dialAddr)
		},
		TLSHandshakeTimeout:   c.timeout,
		ResponseHeaderTimeout: c.timeout,
		DisableKeepAlives:     true,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   c.timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return client, nil
}

// Check gọi GET health_url để kiểm tra máy chủ còn sống.
// Kết quả luôn có giá trị; lỗi được ghi trong HealthResult.Error. Client không đi theo redirect.
// Kết nối dùng đúng địa chỉ IP đã được kiểm tra với CIDR cho phép.
func (c *Checker) Check(ctx context.Context, healthURL string) HealthResult {
	res := HealthResult{CheckedAt: time.Now().UTC()}
	fail := func(msg string) HealthResult {
		res.OK = false
		res.Error = strPtr(msg)
		return res
	}

	u, err := ValidateHealthURL(healthURL)
	if err != nil {
		return fail(err.Error())
	}

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	client, err := c.pinnedClient(ctx, u)
	if err != nil {
		res.Unresponsive = errors.Is(err, ErrUnresponsive)
		return fail(err.Error())
	}
	defer client.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(healthURL), nil)
	if err != nil {
		return fail("cannot create health request")
	}
	req.Header.Set("Authorization", "Bearer "+c.secret)
	req.Header.Set("Accept", "application/json")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		res.Unresponsive = !errors.Is(err, context.Canceled)
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Client.Timeout") {
			return fail("health check timed out")
		}
		return fail("health check connection failed")
	}
	defer resp.Body.Close()
	status := resp.StatusCode
	res.HTTPStatus = &status
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHealthBody+1))
	elapsed := time.Since(start)
	if err != nil {
		res.Unresponsive = !errors.Is(err, context.Canceled)
		return fail("cannot read health response")
	}
	if status != http.StatusOK {
		return fail(fmt.Sprintf("health endpoint returned HTTP %d", status))
	}

	if len(body) > maxHealthBody {
		return fail("health response too large")
	}
	r, ok := httpx.DecodeServiceResponse(status, body)
	var m HealthMetrics
	if !ok || json.Unmarshal(r.Data, &m) != nil || m.ActiveMatches == nil || m.PlayerCount == nil || m.BotCount == nil {
		return fail("invalid health response")
	}
	switch m.Status {
	case "READY", "FULL", "DRAINING":
	default:
		return fail("invalid health status")
	}
	res.Metrics = &m
	res.OK = true
	res.LatencyMS = elapsed.Milliseconds()
	return res
}

// Config uses the same address pinning, redirect policy and timeout as health checks.
func (c *Checker) Config(ctx context.Context, endpoint, method string, body []byte, limit int64) ([]byte, int, error) {
	return c.control(ctx, "config_url", endpoint, method, body, limit)
}

func (c *Checker) Admission(ctx context.Context, endpoint, id string, paused bool) error {
	field := "resume_url"
	if paused {
		field = "drain_url"
	}
	return c.command(ctx, field, endpoint, id)
}

func (c *Checker) Lifecycle(ctx context.Context, endpoint, id, action string) error {
	switch action {
	case "start", "stop", "reset":
		return c.command(ctx, action+"_url", endpoint, id)
	default:
		return errors.New("invalid lifecycle command")
	}
}

func (c *Checker) command(ctx context.Context, field, endpoint, id string) error {
	data, status, err := c.control(ctx, field, endpoint, http.MethodPost, []byte("{}"), maxHealthBody)
	if err != nil {
		return err
	}
	if status == http.StatusNoContent {
		return nil
	}
	var reply struct {
		Success bool `json:"success"`
	}
	if status != http.StatusOK || json.Unmarshal(data, &reply) != nil || !reply.Success {
		return errors.New("command not acknowledged")
	}
	return nil
}

func (c *Checker) control(ctx context.Context, field, endpoint, method string, body []byte, limit int64) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	u, err := ValidateAPIURL(field, endpoint)
	if err != nil {
		return nil, 0, err
	}
	client, err := c.pinnedClient(ctx, u)
	if err != nil {
		return nil, 0, err
	}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.secret)
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPatch || method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, 0, requestFailure(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, res.StatusCode, nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, 0, errors.New("response too large")
	}
	return data, res.StatusCode, requestFailure(err)
}

// WithSecret creates a checker for a single Game Logic Server.
func (c *Checker) WithSecret(secret string) *Checker {
	return NewChecker(secret, c.timeout, c.cidrs)
}

func (c *Checker) Verify(ctx context.Context, healthURL, code, secret string) error {
	u, err := ValidateAPIURL("health_url", healthURL)
	if err != nil || u.Scheme != "https" {
		return errors.New("verification requires an HTTPS health origin")
	}
	u.Path = "/api/internal/matchmaking/verify"
	u.RawPath = ""
	body, err := json.Marshal(map[string]string{"server_secret": secret})
	if err != nil {
		return err
	}
	_, status, err := c.WithSecret(code).control(ctx, "verify_url", u.String(), http.MethodPost, body, maxHealthBody)
	if errors.Is(err, ErrUnresponsive) {
		return err
	}
	if err != nil || status != http.StatusNoContent {
		return errors.New("verification not acknowledged")
	}
	return nil
}

var ErrUnresponsive = errors.New("game server connection failed")

func requestFailure(err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	return errors.Join(ErrUnresponsive, err)
}
