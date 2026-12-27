package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/samber/mo"
)

type AppConfig struct {
	mongoURI       string
	domain         string   // parent of web. and api., such as "nanders.app"
	allowedOrigins []string // web app origins, comma-separated in the environment
	learningOrigin string   // the lesson pages' origin, which may call only Courses (ADR 0024); "" for none
	port           string   // defaults to 8080

	// Who may call /internal/tick. Needed to serve, not to enroll.
	tickAudience            string
	schedulerServiceAccount string

	// Wake Claude for Word Requests and LinkedIn Syncs; off without both of a pair.
	wordRequestsTriggerURL   mo.Option[string]
	wordRequestsTriggerToken mo.Option[string]
	careerSyncTriggerURL     mo.Option[string]
	careerSyncTriggerToken   mo.Option[string]

	messenger MessengerConfig // Telegram bots (ADR 0008); an Assistant without a token is off

	serpAPIKey                           mo.Option[string] // Price Verdicts (ADR 0013)
	statementsBucket                     mo.Option[string] // Statement files (ADR 0014)
	spotifyClientID, spotifyClientSecret mo.Option[string] // Spotify and its Playlist Sync (#309)
}

func loadAppConfig() mo.Result[AppConfig] {
	cfg := AppConfig{
		mongoURI:       os.Getenv("MONGO_URI"),
		domain:         os.Getenv("DOMAIN"),
		learningOrigin: optionalEnv("LEARNING_ORIGIN").OrEmpty(),
		port:           optionalEnv("PORT").OrElse("8080"),

		tickAudience:             os.Getenv("TICK_AUDIENCE"),
		schedulerServiceAccount:  os.Getenv("SCHEDULER_SERVICE_ACCOUNT"),
		wordRequestsTriggerURL:   optionalEnv("WORD_REQUESTS_TRIGGER_URL"),
		wordRequestsTriggerToken: optionalEnv("WORD_REQUESTS_TRIGGER_TOKEN"),
		careerSyncTriggerURL:     optionalEnv("CAREER_SYNC_TRIGGER_URL"),
		careerSyncTriggerToken:   optionalEnv("CAREER_SYNC_TRIGGER_TOKEN"),

		serpAPIKey:          optionalEnv("SERPAPI_KEY"),
		statementsBucket:    optionalEnv("MONEY_STATEMENTS_BUCKET"),
		spotifyClientID:     optionalEnv("SPOTIFY_CLIENT_ID"),
		spotifyClientSecret: optionalEnv("SPOTIFY_CLIENT_SECRET"),
	}
	messenger := loadMessenger()
	if messenger.IsError() {
		return mo.Err[AppConfig](messenger.Error())
	}
	cfg.messenger = messenger.MustGet()
	if cfg.mongoURI == "" {
		return mo.Err[AppConfig](errors.New("MONGO_URI is required"))
	}
	if cfg.domain == "" {
		return mo.Err[AppConfig](errors.New("DOMAIN is required"))
	}
	for origin := range strings.SplitSeq(os.Getenv("ALLOWED_ORIGINS"), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			if originRes := checkOrigin(origin); originRes.IsError() {
				return mo.Err[AppConfig](fmt.Errorf("ALLOWED_ORIGINS: %w", originRes.Error()))
			}
			cfg.allowedOrigins = append(cfg.allowedOrigins, origin)
		}
	}
	if len(cfg.allowedOrigins) == 0 {
		return mo.Err[AppConfig](errors.New("ALLOWED_ORIGINS is required"))
	}
	if cfg.learningOrigin != "" {
		if originRes := checkOrigin(cfg.learningOrigin); originRes.IsError() {
			return mo.Err[AppConfig](fmt.Errorf("LEARNING_ORIGIN: %w", originRes.Error()))
		}
	}
	return mo.Ok(cfg)
}
