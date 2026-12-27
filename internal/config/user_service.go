package config

import "net/http"

// UserServiceURLs là URL đầy đủ của từng API trên Account Service.
type UserServiceURLs struct {
	Authenticate string
	Status       string
	BatchStatus  string
	Data         string
	BatchData    string
	Healthz      string
}

// UserServiceEndpoint mô tả một URL: tên hiển thị, biến môi trường và method gọi tới.
type UserServiceEndpoint struct {
	Name   string
	Env    string
	Method string
	URL    *string
}

// Endpoints liệt kê mọi URL theo thứ tự hiển thị; URL trỏ vào field tương ứng của u.
func (u *UserServiceURLs) Endpoints() []UserServiceEndpoint {
	return []UserServiceEndpoint{
		{"Authenticate player", "USER_SERVICE_AUTHENTICATE_URL", http.MethodPost, &u.Authenticate},
		{"Check player status", "USER_SERVICE_STATUS_URL", http.MethodPost, &u.Status},
		{"Check players status (batch)", "USER_SERVICE_BATCH_STATUS_URL", http.MethodPost, &u.BatchStatus},
		{"Save player data", "USER_SERVICE_DATA_URL", http.MethodPut, &u.Data},
		{"Save players data (batch)", "USER_SERVICE_BATCH_DATA_URL", http.MethodPut, &u.BatchData},
		{"Health check", "USER_SERVICE_HEALTHZ_URL", http.MethodGet, &u.Healthz},
	}
}
