package frontend

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"strconv"
	"strings"
)

const (
	customInvitePrefix = 'C'
	teamInvitePrefix   = 'T'
	inviteMinLength    = 8
	inviteMaxLength    = 18 // Prefix, at most 13 base36 digits for int64, and suffix.
	inviteSuffixLength = 4
)

func (s *Server) newInviteCode(ctx context.Context, game string, prefix byte) (string, error) {
	suffix, err := rand.Int(rand.Reader, big.NewInt(36*36*36*36))
	if err != nil {
		return "", err
	}
	sequence, err := s.redis.NextInviteSequence(ctx, game, prefix)
	if err != nil {
		return "", err
	}
	if sequence <= 0 {
		return "", errors.New("invalid invite sequence")
	}
	return formatInviteCode(prefix, sequence, suffix.Int64()), nil
}

func formatInviteCode(prefix byte, sequence, suffix int64) string {
	counter := strconv.FormatInt(sequence, 36)
	counter = strings.Repeat("0", max(0, inviteMinLength-1-inviteSuffixLength-len(counter))) + counter
	random := strconv.FormatInt(suffix, 36)
	random = strings.Repeat("0", inviteSuffixLength-len(random)) + random
	return string(prefix) + strings.ToUpper(counter+random)
}

func normalizeInviteCode(code string, prefix byte) (string, bool) {
	if len(code) < inviteMinLength || len(code) > inviteMaxLength {
		return "", false
	}
	for i := range len(code) {
		ch := code[i]
		if !(ch >= '0' && ch <= '9' || ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z') {
			return "", false
		}
	}
	code = strings.ToUpper(code)
	return code, code[0] == prefix
}
