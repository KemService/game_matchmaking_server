package ids

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strings"
	"testing"

	"github.com/oklog/ulid/v2"
)

var base64URL = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func checkULID(t *testing.T, value, prefix string) {
	t.Helper()
	if !strings.HasPrefix(value, prefix) {
		t.Fatalf("%q does not start with %q", value, prefix)
	}
	raw := strings.TrimPrefix(value, prefix)
	if len(raw) != 26 {
		t.Fatalf("ULID part of %q has length %d, want 26", value, len(raw))
	}
	if _, err := ulid.ParseStrict(raw); err != nil {
		t.Fatalf("ULID part of %q is invalid: %v", value, err)
	}
	if raw != strings.ToUpper(raw) {
		t.Fatalf("ULID part of %q is not uppercase", value)
	}
}

func TestTicketIDFormat(t *testing.T) {
	id, err := NewTicketID()
	if err != nil {
		t.Fatalf("NewTicketID: %v", err)
	}
	checkULID(t, id, "tkt_")
}

func TestMatchIDFormat(t *testing.T) {
	id, err := NewMatchID()
	if err != nil {
		t.Fatalf("NewMatchID: %v", err)
	}
	checkULID(t, id, "m_")
}

func TestGeneratedIDsDiffer(t *testing.T) {
	a, err := NewTicketID()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewTicketID()
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatalf("two ticket ids are equal: %q", a)
	}
}

func checkToken(t *testing.T, token string) {
	t.Helper()
	if len(token) != 43 {
		t.Fatalf("token %q has length %d, want 43", token, len(token))
	}
	if strings.Contains(token, "=") || !base64URL.MatchString(token) {
		t.Fatalf("token %q is not unpadded base64url", token)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatalf("decode token: %v", err)
	}
	if len(decoded) != 32 {
		t.Fatalf("decoded token has %d bytes, want 32", len(decoded))
	}
}

func TestJoinTokenFormat(t *testing.T) {
	token, err := NewJoinToken()
	if err != nil {
		t.Fatalf("NewJoinToken: %v", err)
	}
	checkToken(t, token)
}

func TestRegistrationKeyFormat(t *testing.T) {
	key, err := NewRegistrationKey()
	if err != nil {
		t.Fatalf("NewRegistrationKey: %v", err)
	}
	if !strings.HasPrefix(key, "mm_reg_") {
		t.Fatalf("key %q does not start with mm_reg_", key)
	}
	checkToken(t, strings.TrimPrefix(key, "mm_reg_"))
	if len(key) != len("mm_reg_")+43 {
		t.Fatalf("key length = %d", len(key))
	}

	prefix := RegistrationKeyPrefix(key)
	if len(prefix) != 16 || prefix != key[:16] {
		t.Fatalf("key_prefix = %q", prefix)
	}
	if !strings.HasPrefix(prefix, "mm_reg_") {
		t.Fatalf("key_prefix %q does not include mm_reg_", prefix)
	}

	last4 := RegistrationKeyLast4(key)
	if len(last4) != 4 || last4 != key[len(key)-4:] {
		t.Fatalf("key_last4 = %q", last4)
	}
}

func TestHashRegistrationKeyStable(t *testing.T) {
	key := "mm_reg_AbCdEfGhIjKlMnOpQrStUvWxYz0123456789abcdefg"
	sum := sha256.Sum256([]byte(key))
	want := hex.EncodeToString(sum[:])

	first := HashRegistrationKey(key)
	second := HashRegistrationKey(key)
	if first != want {
		t.Fatalf("hash = %q, want %q", first, want)
	}
	if first != second {
		t.Fatalf("hash is not stable: %q and %q", first, second)
	}
	if len(first) != 64 || first != strings.ToLower(first) {
		t.Fatalf("hash %q is not 64 lowercase hex characters", first)
	}
	if HashRegistrationKey(key+"x") == first {
		t.Fatal("different keys produced the same hash")
	}
}
