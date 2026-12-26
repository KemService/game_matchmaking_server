package config

import (
	"strings"
	"testing"
)

func TestAdminAPIAdvertisedURL(t *testing.T) {
	t.Setenv("ADMIN_INIT_PASSWORD", "test")
	t.Setenv("DATABASE_URL", "test")
	t.Setenv("REDIS_PASSWORD", "test")
	t.Setenv("REDIS_DB", "0")

	for _, tc := range []struct {
		name, value, want string
		invalid           bool
	}{
		{name: "use browser origin"},
		{name: "configured origin", value: "https://api.example.test:8443/", want: "https://api.example.test:8443"},
		{name: "IPv6", value: "http://[::1]:8082", want: "http://[::1]:8082"},
		{name: "relative URL", value: "/api", invalid: true},
		{name: "credentials", value: "https://user:pass@api.example.test", invalid: true},
		{name: "query", value: "https://api.example.test?key=value", invalid: true},
		{name: "path", value: "https://api.example.test/api", invalid: true},
		{name: "invalid port", value: "https://api.example.test:65536", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ADMIN_API_ADVERTISED_URL", tc.value)
			cfg, err := LoadAdminAPI()
			if tc.invalid {
				if err == nil || !strings.Contains(err.Error(), "ADMIN_API_ADVERTISED_URL") || strings.Contains(err.Error(), tc.value) {
					t.Fatal("expected a configuration error without the supplied URL")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.AdminAPIAdvertisedURL != tc.want {
				t.Fatalf("got %q, want %q", cfg.AdminAPIAdvertisedURL, tc.want)
			}
		})
	}
}
