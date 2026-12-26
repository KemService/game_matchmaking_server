package admin

import (
	"strings"
	"testing"
)

func TestProfileRequestNormalize(t *testing.T) {
	cases := []struct {
		name, displayName, email, wantField string
	}{
		{"valid", " Nguyễn Văn A ", " a@example.com ", ""},
		{"empty name", "  ", "a@example.com", "display_name"},
		{"long name", strings.Repeat("a", 65), "a@example.com", "display_name"},
		{"control character", "a\nb", "a@example.com", "display_name"},
		{"empty email", "A", "", "email"},
		{"no domain", "A", "a@", "email"},
		{"name form", "A", "A <a@example.com>", "email"},
		{"long email", "A", strings.Repeat("a", 250) + "@example.com", "email"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := profileRequest{DisplayName: tc.displayName, Email: tc.email}
			if field, _ := req.normalize(); field != tc.wantField {
				t.Fatalf("field = %q, want %q", field, tc.wantField)
			}
		})
	}
}
