// Package logging tạo logger slog xuất JSON ra stdout.
package logging

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
)

// ParseLevel chuyển LOG_LEVEL thành mức của slog.
func ParseLevel(level string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("LOG_LEVEL must be one of debug, info, warn, error")
	}
}

// New trả về logger JSON ghi ra stdout với mức lọc theo LOG_LEVEL.
func New(level string) (*slog.Logger, error) {
	lvl, err := ParseLevel(level)
	if err != nil {
		return nil, err
	}
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl})
	return slog.New(handler), nil
}

// Setup tạo logger JSON và đặt nó làm logger mặc định của slog.
func Setup(level string) (*slog.Logger, error) {
	logger, err := New(level)
	if err != nil {
		return nil, err
	}
	slog.SetDefault(logger)
	return logger, nil
}
