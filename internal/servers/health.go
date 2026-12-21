// Package servers kiểm tra health của Game Logic Server và quy tắc control_url.
package servers

import (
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

var controlURLPattern = regexp.MustCompile(`^https?://[^/?#@]+/?$`)

// ErrControlURLNotAllowed được trả về khi host của control_url nằm ngoài các CIDR cho phép.
var ErrControlURLNotAllowed = errors.New("control_url host is not in REGISTRATION_ALLOWED_CONTROL_CIDRS")

// HealthResult là kết quả kiểm tra health, khớp kiểu HealthResult của API.
type HealthResult struct {
	OK           bool      `json:"ok"`
	CheckedAt    time.Time `json:"checked_at"`
	LatencyMS    int64     `json:"latency_ms"`
	HTTPStatus   *int      `json:"http_status"`
	Status       *string   `json:"status"`
	CurrentRooms *int      `json:"current_rooms"`
	MaxRooms     *int      `json:"max_rooms"`
	CPUPercent   *float64  `json:"cpu_percent"`
	Error        *string   `json:"error"`
}

type healthResponse struct {
	ServerID     *string  `json:"server_id"`
	GameID       *string  `json:"game_id"`
	Status       *string  `json:"status"`
	CurrentRooms *int     `json:"current_rooms"`
	MaxRooms     *int     `json:"max_rooms"`
	CPUPercent   *float64 `json:"cpu_percent"`
}

// SecretEqual so sánh secret bằng thời gian hằng định, dùng khi service đóng vai trò phía nhận.
func SecretEqual(got, want string) bool {
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// ValidateControlURL kiểm tra control_url chỉ dùng http hoặc https,
// không có userinfo, query, fragment, và path rỗng hoặc "/".
func ValidateControlURL(raw string) (*url.URL, error) {
	if !controlURLPattern.MatchString(raw) {
		return nil, errors.New("control_url must be http:// or https:// without userinfo, query, fragment or path")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("control_url is not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("control_url must use http or https")
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") {
		return nil, errors.New("control_url must not contain userinfo, query or fragment")
	}
	if u.Path != "" && u.Path != "/" {
		return nil, errors.New("control_url must not contain a path")
	}
	if u.Hostname() == "" {
		return nil, errors.New("control_url must contain a host")
	}
	return u, nil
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

// ResolveAllowed phân giải host của control_url và kiểm tra mọi địa chỉ thuộc CIDR cho phép.
// Danh sách CIDR rỗng cho phép mọi địa chỉ.
func ResolveAllowed(ctx context.Context, u *url.URL, cidrs []string) ([]netip.Addr, error) {
	host := u.Hostname()
	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{ip}
	} else {
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			return nil, fmt.Errorf("cannot resolve control_url host")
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
			return nil, ErrControlURLNotAllowed
		}
	}
	return addrs, nil
}

// CheckControlURL kiểm tra định dạng control_url và CIDR cho phép.
func CheckControlURL(ctx context.Context, raw string, cidrs []string) error {
	u, err := ValidateControlURL(raw)
	if err != nil {
		return err
	}
	if len(cidrs) == 0 {
		return nil
	}
	_, err = ResolveAllowed(ctx, u, cidrs)
	return err
}

// Checker gọi GET <control_url>/internal/health.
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

// Check gọi health endpoint và đối chiếu server_id, cùng game_id nếu response có game_id.
// Kết quả luôn có giá trị; lỗi được ghi trong HealthResult.Error. Client không đi theo redirect.
// Kết nối dùng đúng địa chỉ IP đã được kiểm tra với CIDR cho phép.
func (c *Checker) Check(ctx context.Context, controlURL, serverID, gameID string) HealthResult {
	start := time.Now()
	res := HealthResult{CheckedAt: start.UTC()}
	fail := func(msg string) HealthResult {
		res.OK = false
		res.Error = strPtr(msg)
		res.LatencyMS = time.Since(start).Milliseconds()
		return res
	}

	u, err := ValidateControlURL(controlURL)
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

	target := strings.TrimRight(controlURL, "/") + "/internal/health"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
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
	res.Status = hr.Status
	res.CurrentRooms = hr.CurrentRooms
	res.MaxRooms = hr.MaxRooms
	res.CPUPercent = hr.CPUPercent

	if hr.ServerID == nil || hr.Status == nil || hr.CurrentRooms == nil || hr.MaxRooms == nil {
		return fail("health response is missing required fields")
	}
	switch *hr.Status {
	case "ready", "overloaded", "draining":
	default:
		return fail("health response has an invalid status")
	}
	if *hr.ServerID != serverID {
		return fail("server_id in health response does not match")
	}
	if hr.GameID != nil && *hr.GameID != gameID {
		return fail("game_id in health response does not match")
	}
	res.OK = true
	res.LatencyMS = time.Since(start).Milliseconds()
	return res
}
