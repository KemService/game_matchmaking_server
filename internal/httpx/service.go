package httpx

import (
	"encoding/json"
	"net/http"
)

// Codes a service may answer with. They are part of the wire contract.
const (
	CodeOK                 = "OK"
	CodeInvalidRequest     = "INVALID_REQUEST"
	CodeUnauthorized       = "UNAUTHORIZED"
	CodeInvalidToken       = "INVALID_TOKEN"
	CodeUserBanned         = "USER_BANNED"
	CodeServerFull         = "SERVER_FULL"
	CodeDraining           = "DRAINING"
	CodeInternalError      = "INTERNAL_ERROR"
	CodeServiceUnavailable = "SERVICE_UNAVAILABLE"
)

// ServiceResponse is a decoded answer from an outgoing service call.
// Code is CodeOK on success, although error_code is empty on the wire.
type ServiceResponse struct {
	Success bool
	Code    string
	Message string
	Data    json.RawMessage
}

// DecodeServiceResponse reads the common envelope and checks the status/code
// pair before callers use Data. error_code must be empty on success.
func DecodeServiceResponse(status int, body []byte) (ServiceResponse, bool) {
	var w struct {
		Success      *bool           `json:"success"`
		ErrorCode    *string         `json:"error_code"`
		ErrorMessage *string         `json:"error_message"`
		Data         json.RawMessage `json:"data"`
	}
	if json.Unmarshal(body, &w) != nil || w.Success == nil || w.ErrorCode == nil || w.ErrorMessage == nil || len(w.Data) == 0 {
		return ServiceResponse{}, false
	}
	r := ServiceResponse{Success: *w.Success, Code: *w.ErrorCode, Message: *w.ErrorMessage, Data: w.Data}
	if r.Success {
		if r.Code != "" {
			return ServiceResponse{}, false
		}
		r.Code = CodeOK
	}
	return checkServiceResponse(status, r)
}

func checkServiceResponse(status int, r ServiceResponse) (ServiceResponse, bool) {
	expected := 0
	switch r.Code {
	case CodeOK:
		expected = http.StatusOK
	case CodeInvalidRequest:
		expected = http.StatusBadRequest
	case CodeUnauthorized:
		expected = http.StatusUnauthorized
	case CodeInvalidToken, CodeUserBanned:
		expected = http.StatusForbidden
	case CodeServerFull, CodeDraining:
		expected = http.StatusConflict
	case CodeInternalError:
		expected = http.StatusInternalServerError
	case CodeServiceUnavailable:
		expected = http.StatusServiceUnavailable
	default:
		return ServiceResponse{}, false
	}
	return r, status == expected && r.Success == (status == http.StatusOK) && (r.Success || string(r.Data) == "null")
}
