package main

import (
	"strings"
	"testing"
)

func TestPortDefaultsTo8080(t *testing.T) {
	t.Setenv("MONGO_URI", "mongodb://localhost:27017")
	t.Setenv("DOMAIN", "example.com")
	t.Setenv("ALLOWED_ORIGINS", "https://web.example.com")
	for _, a := range assistants {
		t.Setenv("TELEGRAM_BOT_TOKEN_"+strings.ToUpper(a), "")
	}

	for _, tc := range []struct{ port, want string }{
		{"", "8080"},
		{"9090", "9090"},
	} {
		t.Setenv("PORT", tc.port)
		cfg, err := loadAppConfig().Get()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.port != tc.want {
			t.Errorf("port with PORT=%q = %q, want %q", tc.port, cfg.port, tc.want)
		}
	}
}
