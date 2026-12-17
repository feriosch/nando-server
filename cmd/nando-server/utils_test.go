package main

import (
	"maps"
	"strings"
	"testing"

	"github.com/samber/mo"
)

func TestOptionalEnv(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  mo.Option[string]
	}{
		{"", mo.None[string]()},
		{" \n", mo.None[string]()},
		{"made-up", mo.Some("made-up")},
		{" made-up\n", mo.Some("made-up")},
	} {
		t.Setenv("NANDO_TEST_SETTING", tc.value)
		if got := optionalEnv("NANDO_TEST_SETTING"); got != tc.want {
			t.Errorf("optionalEnv of %q = %v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestCheckOrigin(t *testing.T) {
	for _, tc := range []struct {
		origin string
		ok     bool
	}{
		{"https://web.example.com", true},
		{"http://localhost:5173", true},
		{"", false},
		{"*", false},
		{"web.example.com", false},
		{"ftp://web.example.com", false},
		{"https://", false},
		{"https://web.example.com/", false},
		{"https://web.example.com?", false},
		{"https://web.example.com?a=b", false},
		{"https://web.example.com#top", false},
		{"https://user@web.example.com", false},
		{"https://web.example.com:port", false},
	} {
		if got := checkOrigin(tc.origin); got.IsOk() != tc.ok {
			t.Errorf("checkOrigin(%q) ok = %v, want %v", tc.origin, got.IsOk(), tc.ok)
		}
	}
}

func TestValidateTelegramSecret(t *testing.T) {
	for _, tc := range []struct {
		secret string
		ok     bool
	}{
		{"azAZ09_-", true},
		{strings.Repeat("a", 256), true},
		{"", false},
		{strings.Repeat("a", 257), false},
		{"made up", false},
		{"made.up", false},
		{"señal", false},
	} {
		if got := validateTelegramSecret(tc.secret); got.IsOk() != tc.ok {
			t.Errorf("validateTelegramSecret(%q) ok = %v, want %v", tc.secret, got.IsOk(), tc.ok)
		}
	}
}

func TestLoadBotTokens(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN_CORE", " 1:made-up\n")
	t.Setenv("TELEGRAM_BOT_TOKEN_CAREER", "2:made-up")
	t.Setenv("TELEGRAM_BOT_TOKEN_MONEY", " ")

	got, err := loadBotTokens([]string{"core", "career", "money"}).Get()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"core": "1:made-up", "career": "2:made-up"}; !maps.Equal(got, want) {
		t.Errorf("loadBotTokens = %v, want %v", got, want)
	}
}

func TestLoadBotTokensRefusesAMalformedToken(t *testing.T) {
	for _, token := range []string{"1:made up", "1:made/up", "1:made\x01up"} {
		t.Setenv("TELEGRAM_BOT_TOKEN_CORE", token)
		err := loadBotTokens([]string{"core"}).Error()
		if err == nil || !strings.Contains(err.Error(), "TELEGRAM_BOT_TOKEN_CORE") {
			t.Errorf("loadBotTokens with %q: error %v, want one naming TELEGRAM_BOT_TOKEN_CORE", token, err)
		}
	}
}

func TestCheckTick(t *testing.T) {
	if err := checkTick("made-up audience", "made-up account").Error(); err != nil {
		t.Errorf("checkTick with both settings: %v", err)
	}
	for _, tc := range []struct{ audience, account, missing string }{
		{"", "made-up account", "TICK_AUDIENCE"},
		{"made-up audience", "", "SCHEDULER_SERVICE_ACCOUNT"},
	} {
		err := checkTick(tc.audience, tc.account).Error()
		if err == nil || !strings.Contains(err.Error(), tc.missing) {
			t.Errorf("checkTick(%q, %q): error %v, want one naming %s", tc.audience, tc.account, err, tc.missing)
		}
	}
}
