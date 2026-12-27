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

func TestLearningOriginIsOptionalButAnOrigin(t *testing.T) {
	t.Setenv("MONGO_URI", "mongodb://localhost:27017")
	t.Setenv("DOMAIN", "example.com")
	t.Setenv("ALLOWED_ORIGINS", "https://web.example.com")
	for _, a := range assistants {
		t.Setenv("TELEGRAM_BOT_TOKEN_"+strings.ToUpper(a), "")
	}

	for _, tc := range []struct {
		value, want string
		ok          bool
	}{
		{"", "", true},
		{" https://learning.example.com\n", "https://learning.example.com", true},
		{"https://learning.example.com/", "", false},
	} {
		t.Setenv("LEARNING_ORIGIN", tc.value)
		cfg, err := loadAppConfig().Get()
		if (err == nil) != tc.ok {
			t.Errorf("LEARNING_ORIGIN=%q: err = %v, want ok: %v", tc.value, err, tc.ok)
		}
		if tc.ok && cfg.learningOrigin != tc.want {
			t.Errorf("learningOrigin with LEARNING_ORIGIN=%q = %q, want %q", tc.value, cfg.learningOrigin, tc.want)
		}
		if !tc.ok && !strings.Contains(err.Error(), "LEARNING_ORIGIN") {
			t.Errorf("err = %v, want it to name LEARNING_ORIGIN", err)
		}
	}
}
