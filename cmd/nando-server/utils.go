package main

import (
	"errors"
	"net/url"
	"os"
	"strings"
	"unicode"

	"github.com/samber/mo"
)

// optionalEnv is the environment variable name, trimmed, or None when blank.
func optionalEnv(name string) mo.Option[string] {
	return mo.EmptyableToOption(strings.TrimSpace(os.Getenv(name)))
}

// checkOrigin rejects anything a browser would never send as an Origin, such as
// a trailing slash or "*", which would otherwise silently turn CORS off.
func checkOrigin(origin string) mo.Result[bool] {
	u, err := url.Parse(origin)
	if err != nil {
		return mo.Errf[bool]("error parsing origin: %q", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return mo.Errf[bool]("invalid origin scheme: %q", u.Scheme)
	}
	if u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return mo.Errf[bool]("ALLOWED_ORIGINS: %q is not an origin like https://web.example.com", origin)
	}
	return mo.Ok(true)
}

// validateTelegramSecret reports whether Telegram accepts secret as a webhook's secret_token.
func validateTelegramSecret(secret string) mo.Result[bool] {
	// Telegram allows 1-256 characters: letters, digits, _ and -.
	err := mo.Err[bool](errors.New("TELEGRAM_WEBHOOK_SECRET must be 1-256 letters, digits, underscore or dash"))
	if len(secret) == 0 || len(secret) > 256 {
		return err
	}
	for _, r := range secret {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return err
		}
	}
	return mo.Ok(true)
}

// loadBotTokens reads each Assistant's bot token, by Assistant name. One without a token is left out.
func loadBotTokens(assistants []string) mo.Result[map[string]string] {
	tokens := map[string]string{}
	for _, a := range assistants {
		name := "TELEGRAM_BOT_TOKEN_" + strings.ToUpper(a)
		token, ok := optionalEnv(name).Get()
		if !ok {
			continue
		}
		// A bot token is "<bot id>:<secret>", and goes in every Bot API URL.
		if strings.ContainsFunc(token, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '/' }) {
			return mo.Errf[map[string]string]("%s isn't a bot token: store it again as @BotFather gave it", name)
		}
		tokens[a] = token
	}
	return mo.Ok(tokens)
}

// checkTick reports a missing tick setting.
func checkTick(tickAudience, schedulerServiceAccount string) mo.Result[bool] {
	if tickAudience == "" {
		return mo.Err[bool](errors.New("TICK_AUDIENCE is required"))
	}
	if schedulerServiceAccount == "" {
		return mo.Err[bool](errors.New("SCHEDULER_SERVICE_ACCOUNT is required"))
	}
	return mo.Ok(true)
}
