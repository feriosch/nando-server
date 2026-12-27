package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/career/model"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

// See info.md.
const (
	notificationArea  = "career"
	waitingReminderAt = "19:00"
	stepReminderAt    = "20:00"
	syncRepliesWithin = 48 * time.Hour
	noSyncAfter       = 36 * time.Hour
	// Well within the 30 days Core remembers a sent ID for, so none is ever sent twice.
	syncProblemsFor = 7 * 24 * time.Hour
)

var waitingReminderDays = []time.Weekday{time.Monday, time.Thursday}

// NotificationsService is the Module's Notification provider.
type NotificationsService struct {
	settings      *SettingsService
	conversations model.ConversationsRepository
	opportunities model.OpportunitiesRepository
	companies     model.CompaniesRepository
	syncs         model.SyncsRepository
	work          model.WorkRepository
	now           func() time.Time
}

func NewNotifications(settings *SettingsService, conversations model.ConversationsRepository, opportunities model.OpportunitiesRepository,
	companies model.CompaniesRepository, syncs model.SyncsRepository, work model.WorkRepository, now func() time.Time) *NotificationsService {
	return &NotificationsService{
		settings: settings, conversations: conversations, opportunities: opportunities, companies: companies,
		syncs: syncs, work: work, now: now,
	}
}

// DueNotifications are due at slot, in the Owner Time Zone.
func (s *NotificationsService) DueNotifications(ctx context.Context, slot time.Time) ([]coremodel.Notification, error) {
	settings, err := s.settings.Settings(ctx).Get()
	if err != nil {
		return nil, err
	}
	var due []coremodel.Notification
	if settings.Looking {
		if due, err = s.syncReplies(ctx).Get(); err != nil {
			return nil, err
		}
	} else if isWaitingReminderSlot(slot) {
		waiting, err := s.waitingRecruiters(ctx).Get()
		if err != nil {
			return nil, err
		}
		if waiting > 0 {
			day := coremodel.DayOf(slot, slot.Location())
			due = append(due, waitingNotification(coremodel.NotificationID(notificationArea, "replies", day), waiting))
		}
	}
	if sync := settings.GmailCareerSync; sync.Enabled && coreutils.IsAt(slot, sync.Time) {
		// An ask: it waits in the Career Talk and wakes a run (ADR 0010).
		due = append(due, coremodel.Notification{
			ID:    coremodel.NotificationID(notificationArea, "gmail-career-sync", coremodel.DayOf(slot, slot.Location())),
			Title: "📨 Gmail Career Sync",
			Body:  "Filing your Career mail…",
			Asks:  true,
		})
	}
	problems, err := s.syncProblems(ctx, slot.Location()).Get()
	if err != nil {
		return nil, err
	}
	due = append(due, problems...)
	if coreutils.IsAt(slot, stepReminderAt) {
		steps, err := s.tomorrowsSteps(ctx, coremodel.DayOf(slot, slot.Location()).AddDays(1)).Get()
		if err != nil {
			return nil, err
		}
		due = append(due, steps...)
	}
	return due, nil
}

// syncProblems are the Notifications that Syncs aren't reading LinkedIn; see info.md. loc is the Owner Time Zone.
func (s *NotificationsService) syncProblems(ctx context.Context, loc *time.Location) mo.Result[[]coremodel.Notification] {
	var due []coremodel.Notification
	var lastRead time.Time
	latest, err := s.syncs.LatestRead(ctx, 1).Get()
	if err != nil {
		return mo.Err[[]coremodel.Notification](err)
	}
	if len(latest) > 0 {
		lastRead = latest[0].At
		// Before the first Sync the Module isn't live, so none is missed.
		if since := s.now().Sub(lastRead); since >= noSyncAfter && since < noSyncAfter+syncProblemsFor {
			due = append(due, coremodel.Notification{
				ID:    notificationID("no-sync", latest[0].ID.Hex()),
				Title: "No LinkedIn Sync since " + lastRead.In(loc).Weekday().String(),
				Body:  "Check that the Mac is on and its Sync job is loaded",
			})
		}
	}
	expired, err := s.syncs.FirstProblemAfter(ctx, model.ProblemSessionExpired, lastRead).Get()
	if errors.Is(err, coreutils.ErrNotFound) {
		return mo.Ok(due)
	}
	if err != nil {
		return mo.Err[[]coremodel.Notification](err)
	}
	if s.now().Sub(expired.At) >= syncProblemsFor {
		return mo.Ok(due)
	}
	return mo.Ok(append(due, coremodel.Notification{
		ID:    notificationID("sync-problem", expired.ID.Hex()),
		Title: "Log in to LinkedIn again",
		Body:  "Open the Mac and run the Sync's login",
	}))
}

func (s *NotificationsService) tomorrowsSteps(ctx context.Context, tomorrow coremodel.Day) mo.Result[[]coremodel.Notification] {
	open, err := s.opportunities.OpenWithStepOn(ctx, string(tomorrow)).Get()
	if err != nil {
		return mo.Err[[]coremodel.Notification](err)
	}
	var due []coremodel.Notification
	for _, o := range open {
		company, err := s.companies.GetByID(ctx, o.CompanyID).Get()
		if err != nil {
			return mo.Err[[]coremodel.Notification](err)
		}
		for _, step := range o.Steps {
			if step.Date != string(tomorrow) {
				continue
			}
			body := company.Name
			if step.Time != "" {
				body += ", " + step.Time
			}
			due = append(due, coremodel.Notification{
				ID:    notificationID("step", o.ID.Hex(), step.ID.Hex(), step.Date),
				Title: "Tomorrow: " + step.Kind,
				Body:  body,
			})
		}
	}
	return mo.Ok(due)
}

// syncReplies, for a Looking Owner, are for each recent Sync whose Items are all done or set aside, and that led to
// at least one new answer.
func (s *NotificationsService) syncReplies(ctx context.Context) mo.Result[[]coremodel.Notification] {
	recent, err := s.syncs.AllReadSince(ctx, s.now().Add(-syncRepliesWithin)).Get()
	if err != nil {
		return mo.Err[[]coremodel.Notification](err)
	}
	var due []coremodel.Notification
	waiting := -1
	for _, sync := range recent {
		open, err := s.work.AnyOpenFromSync(ctx, sync.ID).Get()
		if err != nil {
			return mo.Err[[]coremodel.Notification](err)
		}
		answered := false
		if !open {
			if answered, err = s.conversations.AnyAnswerFromSync(ctx, sync.ID).Get(); err != nil {
				return mo.Err[[]coremodel.Notification](err)
			}
		}
		if !answered {
			continue
		}
		if waiting < 0 {
			if waiting, err = s.waitingRecruiters(ctx).Get(); err != nil {
				return mo.Err[[]coremodel.Notification](err)
			}
		}
		if waiting > 0 {
			due = append(due, waitingNotification(notificationID("replies", sync.ID.Hex()), waiting))
		}
	}
	return mo.Ok(due)
}

// waitingRecruiters leaves out a reply old enough to turn late, even before the tick's rules turn it.
func (s *NotificationsService) waitingRecruiters(ctx context.Context) mo.Result[int] {
	return s.conversations.WaitingRecruiters(ctx, s.now().Add(-lateAfter))
}

// notificationID is for one that isn't once a Day: career, its kind, then what tells it apart, joined by colons.
func notificationID(kind string, parts ...string) string {
	return strings.Join(append([]string{notificationArea, kind}, parts...), ":")
}

func isWaitingReminderSlot(slot time.Time) bool {
	for _, d := range waitingReminderDays {
		if slot.Weekday() == d && coreutils.IsAt(slot, waitingReminderAt) {
			return true
		}
	}
	return false
}

func waitingNotification(id string, waiting int) coremodel.Notification {
	body := fmt.Sprintf("%d Recruiters are waiting for your reply", waiting)
	if waiting == 1 {
		body = "1 Recruiter is waiting for your reply"
	}
	return coremodel.Notification{ID: id, Title: "Recruiters waiting", Body: body}
}
