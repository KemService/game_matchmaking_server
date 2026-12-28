package admin

import (
	"encoding/json"
	"errors"
)

// decodeData reads the data field of a successful response envelope.
func decodeData(body []byte, dst any) error {
	var envelope struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return err
	}
	if !envelope.Success {
		return errors.New("response is not successful")
	}
	return json.Unmarshal(envelope.Data, dst)
}
