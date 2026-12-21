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
)

const (
	// SecretHeader là header xác thực giữa matchmaking và Game Logic Server.
	SecretHeader = "X-Game-Server-Secret"

	maxHealthBody = 64 << 10
)

const (
	HealthPath = "/internal/health"
	AcceptPath = "/internal/rooms/accept"
)

var apiURLPattern = regexp.MustCompile(`^https?://[^/?#@]+(/[^?#]*)?$`)

// ErrURLNotAllowed được trả về khi host của URL nằm ngoài các CIDR cho phép.
var ErrURLNotAllowed = errors.New("URL host is not in REGISTRATION_ALLOWED_CONTROL_CIDRS")

// HealthResult là kết quả kiểm tra còn sống, khớp kiểu HealthResult của API.
type HealthResult struct {
	OK         bool      `json:"ok"`
	CheckedAt  time.Time `json:"checked_at"`
	LatencyMS  int64     `json:"latency_ms"`
	HTTPStatus *int      `json:"http_status"`
	Error      *string   `json:"error"`
}

type healthResponse struct {
	Alive json.RawMessage `json:"alive"`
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
// không có userinfo, query, fragment, và đường dẫn phải kết thúc bằng expectedPath.
func ValidateAPIURL(field, raw, expectedPath string) (*url.URL, error) {
	invalid := field + " must be a full http:// or https:// URL ending with " + expectedPath + ", without userinfo, query or fragment"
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
	path := strings.TrimRight(u.Path, "/")
	if path != expectedPath && !strings.HasSuffix(path, expectedPath) {
		return nil, errors.New(invalid)
	}
	return u, nil
}

// ValidateHealthURL kiểm tra health_url.
func ValidateHealthURL(raw string) (*url.URL, error) {
	return ValidateAPIURL("health_url", raw, HealthPath)
}

// ValidateAcceptURL kiểm tra accept_url.
func ValidateAcceptURL(raw string) (*url.URL, error) {
	return ValidateAPIURL("accept_url", raw, AcceptPath)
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
			return nil, fmt.Errorf("cannot resolve URL host")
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
func CheckAPIURL(ctx context.Context, field, raw, expectedPath string, cidrs []string) error {
	u, err := ValidateAPIURL(field, raw, expectedPath)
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

// NewChecker tạo checker với GAME_SERVER_SECRET, timeout HEALTHCHECK_TIMEOUT_MS và CIDR cho phép.
func NewChecker(secret string, timeout time.Duration, cidrs []string) *Checker {
	return &Checker{secret: secret, timeout: timeout, cidrs: cidrs}
}

func strPtr(s string) *string { return &s }

func isJSONObject(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

// Check gọi GET health_url để kiểm tra máy chủ còn sống.
// Thành công khi HTTP 200 và JSON có "alive": true.
// Kết quả luôn có giá trị; lỗi được ghi trong HealthResult.Error. Client không đi theo redirect.
// Kết nối dùng đúng địa chỉ IP đã được kiểm tra với CIDR cho phép.
func (c *Checker) Check(ctx context.Context, healthURL string) HealthResult {
	start := time.Now()
	res := HealthResult{CheckedAt: start.UTC()}
	fail := func(msg string) HealthResult {
		res.OK = false
		res.Error = strPtr(msg)
		res.LatencyMS = time.Since(start).Milliseconds()
		return res
	}

	u, err := ValidateHealthURL(healthURL)
	if err != nil {
		return fail(err.Error())
	}

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	addrs, err := ResolveAllowed(ctx, u, c.cidrs)
	if err != nil {
		return fail(err.Error())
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
	defer transport.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(healthURL), nil)
	if err != nil {
		return fail("cannot create health request")
	}
	req.Header.Set(SecretHeader, c.secret)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Client.Timeout") {
			return fail("health check timed out")
		}
		return fail("health check connection failed")
	}
	defer resp.Body.Close()
	status := resp.StatusCode
	res.HTTPStatus = &status
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHealthBody))
	if err != nil {
		return fail("cannot read health response")
	}
	if status != http.StatusOK {
		return fail(fmt.Sprintf("health endpoint returned HTTP %d", status))
	}

	var hr healthResponse
	if err := json.Unmarshal(body, &hr); err != nil {
		return fail("health response is not valid JSON")
	}
	if string(bytes.TrimSpace(hr.Alive)) != "true" {
		return fail("health response does not report alive: true")
	}
	if !json.Valid(body) || !isJSONObject(body) {
		return fail("health response is not valid JSON")
	}
	res.OK = true
	res.LatencyMS = time.Since(start).Milliseconds()
	return res
}
