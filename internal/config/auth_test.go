package config

import "testing"

func TestUserServiceSettings(t *testing.T) {
	t.Setenv("DATABASE_URL", t.Name())
	t.Setenv("REDIS_PASSWORD", t.Name())
	t.Setenv("ADMIN_INIT_PASSWORD", t.Name())
	var urls UserServiceURLs
	endpoints := urls.Endpoints()
	loaders := map[string]func() (*Config, error){"frontend": LoadFrontend, "admin": LoadAdminAPI}
	for name, load := range loaders {
		t.Run(name, func(t *testing.T) {
			t.Setenv("AUTH_MODE", "disabled")
			t.Setenv("USER_SERVICE_SECRET", "")
			for _, e := range endpoints {
				t.Setenv(e.Env, "")
			}
			if _, err := load(); err != nil {
				t.Fatal(err)
			}
			t.Setenv("AUTH_MODE", "enabled")
			for _, e := range endpoints {
				t.Setenv(e.Env, "https://host/"+e.Env)
			}
			if _, err := load(); err == nil {
				t.Fatal("missing user service secret allowed")
			}
			t.Setenv("USER_SERVICE_SECRET", t.Name())
			cfg, err := load()
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range cfg.UserServiceURLs.Endpoints() {
				if *e.URL != "https://host/"+e.Env {
					t.Errorf("%s = %q", e.Env, *e.URL)
				}
			}
			for _, e := range endpoints {
				t.Setenv(e.Env, "")
				if _, err := load(); err == nil {
					t.Fatalf("missing %s allowed", e.Env)
				}
				t.Setenv(e.Env, "https://host/"+e.Env)
			}
		})
	}
}
