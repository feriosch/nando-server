package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/samber/mo"
)

// sentNotificationTTL is far longer than a tick is retried or a provider returns the same Notification.
const sentNotificationTTL = 30 * 24 * time.Hour

// NotificationsService runs the tick: it sends the due Notifications in the Messenger (ADR 0008) and runs the
// tick jobs.
type NotificationsService struct {
	sentNotifications model.SentNotificationsRepository
	settings          *SettingsService
	providers         []model.NotificationProvider
	tickJobs          []model.TickJob
	messenger         notifier

	verifySchedulerToken func(ctx context.Context, token string) error
	now                  func() time.Time
}

type notifier interface {
	On() bool // whether it can send at all
	Notify(ctx context.Context, n model.Notification) error
}

// SetMessenger is called once, before serving.
func (s *NotificationsService) SetMessenger(m notifier) {
	s.messenger = m
}

// NewNotifications accepts only ticks whose token verifySchedulerToken accepts. Core's own provider, the Gmail
// Digest, is already added.
func NewNotifications(
	sentNotifications model.SentNotificationsRepository,
	settings *SettingsService,
	verifySchedulerToken func(ctx context.Context, token string) error,
	now func() time.Time,
) (*NotificationsService, error) {
	if verifySchedulerToken == nil {
		return nil, errors.New("verifySchedulerToken is required")
	}
	return &NotificationsService{
		sentNotifications: sentNotifications,
		settings:          settings,
		providers:         []model.NotificationProvider{gmailDigest{settings: settings.Settings}},

		verifySchedulerToken: verifySchedulerToken,
		now:                  now,
	}, nil
}

func (s *NotificationsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /internal/tick", s.tick)
}

// AddNotificationProvider is for startup only: providers aren't guarded for concurrent use.
func (s *NotificationsService) AddNotificationProvider(p model.NotificationProvider) {
	s.providers = append(s.providers, p)
}

// AddTickJob is for startup only: tick jobs aren't guarded for concurrent use.
func (s *NotificationsService) AddTickJob(j model.TickJob) {
	s.tickJobs = append(s.tickJobs, j)
}

// tick is called by Cloud Scheduler every 5 minutes.
func (s *NotificationsService) tick(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		http.Error(w, "a scheduler token is required", http.StatusUnauthorized)
		return
	}
	if err := s.verifySchedulerToken(r.Context(), token); err != nil {
		log.Printf("tick: rejected token: %v", err)
		http.Error(w, "not the scheduler", http.StatusUnauthorized)
		return
	}
	// A tick job that fails doesn't stop the Notifications, nor they it.
	errs := []error{s.sendDueNotifications(r.Context())}
	for _, j := range s.tickJobs {
		errs = append(errs, j.RunAtTick(r.Context()))
	}
	if err := errors.Join(errs...); err != nil {
		utils.ServerError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sendDueNotifications carries on after a provider or a Notification fails, and returns the errors at the end, so
// the scheduler retries the tick. With no bot to send them, nothing is sent or recorded.
func (s *NotificationsService) sendDueNotifications(ctx context.Context) error {
	slot := s.currentSlot(ctx)
	if slot.IsError() {
		logTick(nil, 1)
		return slot.Error()
	}
	on := s.messenger != nil && s.messenger.On()
	var errs []error
	var sent []sentNotification
	unsent := 0
	for _, p := range s.providers {
		dueNotifications := mo.TupleToResult(p.DueNotifications(ctx, slot.MustGet()))
		if dueNotifications.IsError() {
			errs = append(errs, dueNotifications.Error())
			continue
		}
		if !on {
			unsent += len(dueNotifications.MustGet())
			continue
		}
		for _, n := range dueNotifications.MustGet() {
			// Claimed before sending: better lost than possibly sent twice.
			claimed := s.sentNotifications.Claim(ctx, n.ID, s.now(), s.now().Add(sentNotificationTTL))
			if claimed.IsError() {
				errs = append(errs, fmt.Errorf("record Notification %.80s as sent: %w", n.ID, claimed.Error()))
				continue
			}
			if !claimed.MustGet() {
				continue
			}
			refused := false
			if err := s.messenger.Notify(ctx, n); err != nil {
				log.Printf("send Notification %s in Telegram: %v", n.ID, err)
				refused = true
			}
			sent = append(sent, sentNotification{id: n.ID, refused: refused})
		}
	}
	if unsent > 0 {
		// Not recorded as sent, so one still due goes out once a bot has a token.
		line := "tick: " + utils.Counted(unsent, "Notification") + " due, but no Assistant has a bot to send them"
		if len(errs) > 0 {
			line += ", " + utils.Counted(len(errs), "error")
		}
		log.Print(line)
		return errors.Join(errs...)
	}
	logTick(sent, len(errs))
	return errors.Join(errs...)
}

// logTick logs the tick's one line. Only a tick without errors says nothing was due.
func logTick(sent []sentNotification, errs int) {
	switch {
	case len(sent) == 0 && errs == 0:
		log.Print("tick: no Notifications due")
	case len(sent) == 0:
		log.Printf("tick: no Notifications sent, %s", utils.Counted(errs, "error"))
	default:
		head := "tick: sent " + utils.Counted(len(sent), "Notification") + " in Telegram"
		if errs > 0 {
			head += ", " + utils.Counted(errs, "error")
		}
		reports := make([]string, len(sent))
		for i, n := range sent {
			reports[i] = n.String()
		}
		log.Printf("%s: %s", head, strings.Join(reports, ", "))
	}
}

type sentNotification struct {
	id      string
	refused bool
}

// String is such as "calories:weigh-in-reminder:2026-11-16 (sent)", or "(refused)" if Telegram refused it.
func (n sentNotification) String() string {
	if n.refused {
		return n.id + " (refused)"
	}
	return n.id + " (sent)"
}

// currentSlot is the half hour on the Owner's clock, not UTC's, so it is at :00 or :30 even where the offset is
// +5:45.
func (s *NotificationsService) currentSlot(ctx context.Context) mo.Result[time.Time] {
	timezone := s.settings.OwnerTimeZone(ctx)
	if timezone.IsError() {
		return mo.Err[time.Time](timezone.Error())
	}
	now := s.now().In(timezone.MustGet())
	return mo.Ok(time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), now.Minute()/30*30, 0, 0, timezone.MustGet()))
}
