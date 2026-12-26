// Package httpx cung cấp phản hồi JSON, envelope lỗi, middleware và healthcheck.
package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	// RequestIDHeader là header mang mã định danh của request.
	RequestIDHeader = "X-Request-Id"

	healthcheckTimeout = 1500 * time.Millisecond
)

type contextKey struct{}

var requestIDKey contextKey

// Response là envelope dùng chung cho mọi phản hồi HTTP có body.
// Khi thành công, ErrorCode và ErrorMessage là chuỗi rỗng. Khi lỗi, Data là null.
type Response struct {
	Success      bool   `json:"success"`
	ErrorCode    string `json:"error_code"`
	ErrorMessage string `json:"error_message"`
	Data         any    `json:"data"`
	Details      any    `json:"details,omitempty"`
}

// WriteJSON ghi envelope thành công với v trong trường data.
// status 204 không có body.
func WriteJSON(w http.ResponseWriter, status int, v any) error {
	return writeResponse(w, status, Response{Success: true, Data: v})
}

func writeResponse(w http.ResponseWriter, status int, body Response) error {
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return nil
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		return fmt.Errorf("write json response: %w", err)
	}
	return nil
}

// WriteError ghi envelope lỗi với success=false và data=null.
// details bằng nil thì trường details được bỏ qua.
func WriteError(w http.ResponseWriter, status int, code, message string, details any) error {
	return writeResponse(w, status, Response{ErrorCode: code, ErrorMessage: message, Details: details})
}

func newRequestID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate request id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func validRequestID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}

// RequestIDFromContext trả về request id đã gắn bởi middleware RequestID.
func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// RequestID gắn request id vào context và header phản hồi.
// Giá trị X-Request-Id hợp lệ từ client được giữ lại; nếu không, middleware sinh id mới.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(RequestIDHeader)
		if !validRequestID(id) {
			generated, err := newRequestID()
			if err != nil {
				slog.Error("generate request id failed")
				if writeErr := WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error", nil); writeErr != nil {
					slog.Error("write error response failed")
				}
				return
			}
			id = generated
		}
		w.Header().Set(RequestIDHeader, id)
		ctx := context.WithValue(r.Context(), requestIDKey, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type statusWriter struct {
	http.ResponseWriter
	wroteHeader bool
}

func (w *statusWriter) WriteHeader(status int) {
	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	w.wroteHeader = true
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// Recover bắt panic trong handler, ghi log và trả envelope INTERNAL_ERROR.
// Nội dung panic không được đưa vào response.
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				slog.Error("panic recovered",
					"request_id", RequestIDFromContext(r.Context()),
					"method", r.Method,
					"path", r.URL.Path,
				)
				if sw.wroteHeader {
					return
				}
				if err := WriteError(sw, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error", nil); err != nil {
					slog.Error("write error response failed", "request_id", RequestIDFromContext(r.Context()))
				}
			}
		}()
		next.ServeHTTP(sw, r)
	})
}

// Middleware gắn Recover bên ngoài RequestID.
func Middleware(next http.Handler) http.Handler {
	return Recover(RequestID(next))
}

// PortFromAddr lấy cổng từ địa chỉ lắng nghe như ":8080", "0.0.0.0:8080" hoặc "[::]:8080".
func PortFromAddr(addr string) (string, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", fmt.Errorf("listen address is empty")
	}
	if !strings.Contains(addr, ":") {
		if _, err := net.LookupPort("tcp", addr); err != nil {
			return "", fmt.Errorf("invalid port in listen address")
		}
		return addr, nil
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("invalid listen address")
	}
	if port == "" {
		return "", fmt.Errorf("listen address has no port")
	}
	return port, nil
}

// CheckHealth gọi GET http://127.0.0.1:<port>/healthz và trả lỗi nếu không nhận 200.
func CheckHealth(ctx context.Context, port string) error {
	url := "http://127.0.0.1:" + port + "/healthz"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("create healthcheck request: %w", err)
	}
	client := &http.Client{
		Timeout: healthcheckTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("healthcheck request failed")
	}
	defer resp.Body.Close()
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		return fmt.Errorf("read healthcheck response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck returned status %d", resp.StatusCode)
	}
	return nil
}

// HealthcheckExitCode kiểm tra /healthz trên cổng của listenAddr và trả 0 hoặc 1.
func HealthcheckExitCode(listenAddr string) int {
	port, err := PortFromAddr(listenAddr)
	if err != nil {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), healthcheckTimeout)
	defer cancel()
	if err := CheckHealth(ctx, port); err != nil {
		return 1
	}
	return 0
}

// HealthcheckRequested cho biết tham số dòng lệnh có cờ -healthcheck hay --healthcheck.
func HealthcheckRequested(args []string) bool {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	requested := fs.Bool("healthcheck", false, "check GET /healthz and exit")
	if err := fs.Parse(args); err != nil {
		for _, arg := range args {
			if arg == "-healthcheck" || arg == "--healthcheck" {
				return true
			}
		}
		return false
	}
	return *requested
}

// RunHealthcheckIfRequested thoát tiến trình với mã 0 hoặc 1 khi có cờ -healthcheck.
// Nếu không có cờ, hàm trả về để chương trình tiếp tục khởi động.
func RunHealthcheckIfRequested(listenAddr string) {
	if !HealthcheckRequested(os.Args[1:]) {
		return
	}
	os.Exit(HealthcheckExitCode(listenAddr))
}
