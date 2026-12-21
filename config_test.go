package main

import "testing"

// TestLoadConfigBindPort は環境変数と既定値のバインドポート設定を検証する。
func TestLoadConfigBindPort(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGIN", "")

	t.Run("environment value", func(t *testing.T) {
		t.Setenv("BIND_PORT", "127.0.0.1:12000")

		config, err := loadConfig()
		if err != nil {
			t.Fatalf("loadConfig: %v", err)
		}
		if config.BindPort != "127.0.0.1:12000" {
			t.Errorf("BindPort = %q, want %q", config.BindPort, "127.0.0.1:12000")
		}
	})

	t.Run("default when unset", func(t *testing.T) {
		t.Setenv("BIND_PORT", "")

		config, err := loadConfig()
		if err != nil {
			t.Fatalf("loadConfig: %v", err)
		}
		if config.BindPort != "localhost:11000" {
			t.Errorf("BindPort = %q, want %q", config.BindPort, "localhost:11000")
		}
	})
}
