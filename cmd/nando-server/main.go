// Command nando-server runs Nando's HTTP API.
//
//	nando-server          serve the API
//	nando-server enroll   print an Enrollment Code for registering a Passkey
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/golobby/container/v3"

	"github.com/feriosch/nando-server/internal/calories"
	"github.com/feriosch/nando-server/internal/career"
	"github.com/feriosch/nando-server/internal/core"
	"github.com/feriosch/nando-server/internal/courses"
	"github.com/feriosch/nando-server/internal/japanese"
	"github.com/feriosch/nando-server/internal/money"
	"github.com/feriosch/nando-server/internal/music"
	"github.com/feriosch/nando-server/internal/server"
	"github.com/feriosch/nando-server/internal/travel"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	appConfigRes := loadAppConfig()
	if appConfigRes.IsError() {
		return appConfigRes.Error()
	}
	appConfig := appConfigRes.MustGet()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c := container.New()
	if err := server.RegisterDatabases(connectCtx, c, appConfig.mongoURI); err != nil {
		return err
	}
	var dbs server.Databases
	defer func() {
		// Cloud Run allows 10s after SIGTERM: up to 8s draining requests, 2s here.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := dbs.Disconnect(ctx); err != nil {
			log.Printf("disconnect MongoDB: %v", err)
		}
	}()
	if err := c.Fill(&dbs); err != nil {
		return err
	}

	// Core and each Module get only their own database; Modules also get Core service.
	nandoCore, err := core.New(connectCtx, dbs.Core, core.Config{
		Domain:  appConfig.domain,
		Origins: appConfig.allowedOrigins,

		VerifySchedulerToken: core.VerifyGoogleSchedulerToken(appConfig.tickAudience, appConfig.schedulerServiceAccount),
		Messenger: core.MessengerConfig{
			OwnerID:       appConfig.messenger.ownerID,
			WebhookSecret: appConfig.messenger.webhookSecret,
			BotTokens:     appConfig.messenger.botTokens,
			TriggerURL:    appConfig.messenger.triggerURL.OrEmpty(),
			TriggerToken:  appConfig.messenger.triggerToken.OrEmpty(),
		},
	})
	if err != nil {
		return err
	}
	caloriesModule, err := calories.NewCaloriesModule(connectCtx, dbs.Calories, nandoCore.Service(), calories.Config{})
	if err != nil {
		return err
	}
	nandoCore.AddToolProvider(caloriesModule.ToolProvider())
	nandoCore.AddNotificationProvider(caloriesModule.NotificationProvider())
	for _, route := range caloriesModule.SyncKeyRoutes() {
		nandoCore.OpenToSyncKeys(route)
	}
	nandoCore.AddAssistant(caloriesModule.Assistant())
	japaneseModule, err := japanese.NewJapaneseModule(connectCtx, dbs.Japanese, nandoCore.Service(), japanese.Config{
		WordRequestsTriggerURL:   appConfig.wordRequestsTriggerURL.OrEmpty(),
		WordRequestsTriggerToken: appConfig.wordRequestsTriggerToken.OrEmpty(),
	})
	if err != nil {
		return err
	}
	nandoCore.AddToolProvider(japaneseModule.ToolProvider())
	nandoCore.AddNotificationProvider(japaneseModule.NotificationProvider())
	nandoCore.AddAssistant(japaneseModule.Assistant())
	nandoCore.AddTickJob(japaneseModule.TickJob())
	careerModule, err := career.NewCareerModule(connectCtx, dbs.Career, nandoCore.Service(), career.Config{
		SyncTriggerURL:   appConfig.careerSyncTriggerURL.OrEmpty(),
		SyncTriggerToken: appConfig.careerSyncTriggerToken.OrEmpty(),
	})
	if err != nil {
		return err
	}
	nandoCore.AddToolProvider(careerModule.ToolProvider())
	nandoCore.AddNotificationProvider(careerModule.NotificationProvider())
	nandoCore.AddAssistant(careerModule.Assistant())
	nandoCore.AddTickJob(careerModule.TickJob())
	travelModule, err := travel.NewTravelModule(connectCtx, dbs.Travel, nandoCore.Service(), travel.Config{
		SerpAPIKey: appConfig.serpAPIKey.OrEmpty(),
	})
	if err != nil {
		return err
	}
	nandoCore.AddToolProvider(travelModule.ToolProvider())
	nandoCore.AddNotificationProvider(travelModule.NotificationProvider())
	nandoCore.AddAssistant(travelModule.Assistant())
	moneyModule, err := money.NewMoneyModule(connectCtx, dbs.Money, nandoCore.Service(), money.Config{
		StatementsBucket: appConfig.statementsBucket.OrEmpty(),
	})
	if err != nil {
		return err
	}
	nandoCore.AddToolProvider(moneyModule.ToolProvider())
	nandoCore.AddNotificationProvider(moneyModule.NotificationProvider())
	nandoCore.AddAssistant(moneyModule.Assistant())
	musicModule, err := music.NewMusicModule(connectCtx, dbs.Music, nandoCore.Service(), music.Config{
		SpotifyClientID:     appConfig.spotifyClientID.OrEmpty(),
		SpotifyClientSecret: appConfig.spotifyClientSecret.OrEmpty(),
		// As Core builds its own and the web app's URLs from DOMAIN.
		RedirectURL: "https://api." + appConfig.domain + "/api/music/spotify/callback",
		WebURL:      "https://web." + appConfig.domain,
	})
	if err != nil {
		return err
	}
	defer func() {
		// Playlist Syncs started by Song changes may finish before MongoDB is
		// disconnected, within Cloud Run's grace period: one cut short is made
		// up at a later tick.
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		musicModule.WaitForSyncs(ctx)
	}()
	nandoCore.AddToolProvider(musicModule.ToolProvider())
	nandoCore.AddNotificationProvider(musicModule.NotificationProvider())
	nandoCore.AddAssistant(musicModule.Assistant())
	nandoCore.AddTickJob(musicModule.TickJob())
	coursesModule, err := courses.NewCoursesModule(connectCtx, dbs.Courses, nandoCore.Service())
	if err != nil {
		return err
	}

	switch args := os.Args[1:]; {
	case len(args) == 1 && args[0] == "enroll":
		code := nandoCore.IssueEnrollmentCode(ctx)
		if code.IsError() {
			return code.Error()
		}
		fmt.Printf("Enrollment Code: %s\nValid for one Passkey, for the next 15 minutes.\n", code.MustGet())
		return nil
	case len(args) > 0:
		return fmt.Errorf("unknown arguments %q; the only command is enroll", args)
	}
	if tickRes := checkTick(appConfig.tickAudience, appConfig.schedulerServiceAccount); tickRes.IsError() {
		return tickRes.Error()
	}

	// A bot Telegram refuses now keeps its earlier webhook, if any: worth a
	// log, not worth refusing to serve.
	webhooksCtx, cancelWebhooks := context.WithTimeout(ctx, 15*time.Second)
	if err := nandoCore.RegisterWebhooks(webhooksCtx); err != nil {
		log.Printf("register Telegram webhooks: %v", err)
	}
	cancelWebhooks()

	srv := &http.Server{
		Addr: ":" + appConfig.port,
		Handler: server.New(server.Config{
			AllowedOrigins: appConfig.allowedOrigins,
			LearningOrigin: appConfig.learningOrigin,
			Core:           nandoCore,
			Modules:        []server.Module{caloriesModule, japaneseModule, careerModule, travelModule, moneyModule, musicModule, coursesModule},
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	shutdownDone := make(chan error, 1)
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		shutdownDone <- srv.Shutdown(shutdownCtx)
	}()

	log.Printf("listening on :%s", appConfig.port)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	// ListenAndServe returns as soon as Shutdown starts; wait for in-flight
	// requests to finish before MongoDB is disconnected.
	return <-shutdownDone
}
