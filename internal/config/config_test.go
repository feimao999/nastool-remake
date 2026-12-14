package config

import "testing"

func TestLoadDefaultsAndEnv(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("DATA_DIR", "")
	t.Setenv("DISABLE_LOCAL_LOGIN", "")

	cfg := Load()
	if cfg.Port != "3000" || cfg.DataDir != "./config" || cfg.DisableLocalLogin {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	t.Setenv("PORT", "8090")
	t.Setenv("DATA_DIR", "/data/nas")
	t.Setenv("DISABLE_LOCAL_LOGIN", "true")

	cfg = Load()
	if cfg.Port != "8090" || cfg.DataDir != "/data/nas" || !cfg.DisableLocalLogin {
		t.Fatalf("unexpected env overrides: %+v", cfg)
	}
}
