package main

import (
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/samber/mo"
)

// MessengerConfig is the Messenger's part of config.
type MessengerConfig struct {
	// Both required with any bot token.
	ownerID       int64
	webhookSecret string

	botTokens map[string]string // by Assistant name

	// Wake Claude to answer the Owner; off without both.
	triggerURL   mo.Option[string]
	triggerToken mo.Option[string]
}

// assistants is every Assistant's name: the modules
var assistants = []string{"core", "japanese", "career", "calories", "travel", "money", "music"}

func loadMessenger() mo.Result[MessengerConfig] {
	// Each value without the spaces and newlines around it, as pasted or as
	// `openssl rand -hex` prints it.
	env := func(name string) string { return strings.TrimSpace(os.Getenv(name)) }
	m := MessengerConfig{
		webhookSecret: env("TELEGRAM_WEBHOOK_SECRET"),
		triggerURL:    optionalEnv("MESSENGER_TRIGGER_URL"),
		triggerToken:  optionalEnv("MESSENGER_TRIGGER_TOKEN"),
	}
	botTokens := loadBotTokens(assistants)
	if botTokens.IsError() {
		return mo.Err[MessengerConfig](botTokens.Error())
	}
	m.botTokens = botTokens.MustGet()
	if len(m.botTokens) == 0 {
		return mo.Ok(m)
	}
	id, err := strconv.ParseInt(env("TELEGRAM_OWNER_ID"), 10, 64)
	if err != nil || id <= 0 {
		errMsg := "TELEGRAM_OWNER_ID is required with a bot token, as the Owner's numeric Telegram user ID"
		return mo.Err[MessengerConfig](errors.New(errMsg))
	}
	m.ownerID = id
	if telegramSecretValidation := validateTelegramSecret(m.webhookSecret); telegramSecretValidation.IsError() {
		return mo.Err[MessengerConfig](telegramSecretValidation.Error())
	}
	return mo.Ok(m)
}
