package httpx

import (
	"encoding/json"
	"net/http"
)

// ServiceResponse is the common wire format of outgoing service calls.
type ServiceResponse struct {
	Success *bool           `json:"success"`
	Code    string          `json:"code"`
	Message *string         `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// DecodeServiceResponse checks the status/code pair before callers use Data.
func DecodeServiceResponse(status int, body []byte) (ServiceResponse, bool) {
	var r ServiceResponse
	if json.Unmarshal(body, &r) != nil || r.Success == nil || r.Message == nil || len(r.Data) == 0 {
		return ServiceResponse{}, false
	}
	expected := 0
	switch r.Code {
	case "OK":
		expected = http.StatusOK
	case "INVALID_REQUEST":
		expected = http.StatusBadRequest
	case "UNAUTHORIZED":
		expected = http.StatusUnauthorized
	case "INVALID_TOKEN", "USER_BANNED":
		expected = http.StatusForbidden
	case "SERVER_FULL", "DRAINING":
		expected = http.StatusConflict
	case "INTERNAL_ERROR":
		expected = http.StatusInternalServerError
	case "SERVICE_UNAVAILABLE":
		expected = http.StatusServiceUnavailable
	default:
		return ServiceResponse{}, false
	}
	return r, status == expected && *r.Success == (status == http.StatusOK) && (*r.Success || string(r.Data) == "null")
}
