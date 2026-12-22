package config

import "testing"

func TestFrontendSecrets(t *testing.T) {
	t.Setenv("DATABASE_URL", t.Name())
	t.Setenv("REDIS_PASSWORD", t.Name())
	t.Setenv("AUTH_MODE", "disabled")
	t.Setenv("USER_SERVICE_URL", "")
	t.Setenv("GAME_SERVER_SECRET", "")
	t.Setenv("USER_SERVICE_SECRET", "")
	if _, err := LoadFrontend(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AUTH_MODE", "enabled")
	t.Setenv("USER_SERVICE_URL", "https://"+t.Name())
	if _, err := LoadFrontend(); err == nil {
		t.Fatal("missing user service secret allowed")
	}
	t.Setenv("USER_SERVICE_SECRET", t.Name())
	if _, err := LoadFrontend(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("USER_SERVICE_URL", "")
	if _, err := LoadFrontend(); err == nil {
		t.Fatal("missing URL allowed")
	}
}
