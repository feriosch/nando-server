package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/feriosch/nando-server/internal/career/model"
	careerutils "github.com/feriosch/nando-server/internal/career/utils"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

// See info.md.
const (
	firstSyncHour   = 7 // in the Owner Time Zone
	syncSince       = "2025-01-01"
	syncsPerDay     = 2
	syncGap         = 6 * time.Hour
	syncBatchWindow = 10 * time.Minute
)

// SyncsService serves the Tools the Mac's Sync script calls.
type SyncsService struct {
	scheduledTask *coreutils.ScheduledTask
	syncs         model.SyncsRepository
	conversations model.ConversationsRepository
	recruiters    model.RecruitersRepository
	work          model.WorkRepository
	core          coremodel.CoreService
}

func NewSyncs(scheduledTask *coreutils.ScheduledTask, syncs model.SyncsRepository, conversations model.ConversationsRepository,
	recruiters model.RecruitersRepository, work model.WorkRepository, core coremodel.CoreService) *SyncsService {
	return &SyncsService{scheduledTask: scheduledTask, syncs: syncs, conversations: conversations, recruiters: recruiters, work: work, core: core}
}

func (s *SyncsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "career_sync_status",
		Description: "For the Owner's Mac, before a Sync reads LinkedIn: whether a Sync is due now, " +
			"the oldest Day whose messages it reads (since, YYYY-MM-DD), and every thread Nando holds " +
			"with when its newest message was sent, so the script opens only threads with newer ones. " +
			"An ignored thread isn't about a role: never send its messages. " +
			"readThrough is false when the newest Sync that read LinkedIn stopped early: then also open the held threads " +
			"after one with nothing new, as that Sync may not have reached them. " +
			"Answers {\"due\": bool, \"since\", \"threads\": [{\"threadId\", \"newest\", \"ignored\"}], \"readThrough\": bool}.",
		InputSchema: json.RawMessage(`{"type":"object"}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.statusTool(ctx, arguments).Get()
		},
	}, {
		Name: "career_record_sync",
		Description: "For the Owner's Mac: records a Sync, with the new messages of each LinkedIn thread it opened. " +
			"Each message is from the owner or the other person, with when it was sent and LinkedIn's id for it if known. " +
			"Messages Nando already holds are skipped. If the script couldn't read LinkedIn, it sends only a problem: " +
			"session_expired when LinkedIn wants the Owner to log in again. " +
			"A Sync sent in batches is one Sync: send each batch after the first, within 10 minutes of it, with sync, the id the first was answered with. " +
			"If it stopped before reading every thread it had to, at its cap or at a problem, send stoppedEarly with the first batch, or with no threads, not with the problem. " +
			"Answers {\"sync\": id, \"stored\": how many new messages were stored}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"sync":{"type":"string","description":"On every batch after a Sync's first, within 10 minutes of it: the id the first was answered with, so the batches count as one Sync."},` +
			`"threads":{"type":"array","items":{"type":"object","properties":{` +
			`"threadId":{"type":"string"},` +
			`"url":{"type":"string"},` +
			`"person":{"type":"object","properties":{"name":{"type":"string"},"profileUrl":{"type":"string"}}},` +
			`"messages":{"type":"array","items":{"type":"object","properties":{` +
			`"id":{"type":"string"},` +
			`"from":{"type":"string","enum":["owner","other"]},` +
			`"sentAt":{"type":"string","format":"date-time"},` +
			`"text":{"type":"string"}},` +
			`"required":["from","sentAt","text"]}}},` +
			`"required":["threadId","messages"]}},` +
			`"problem":{"type":"object","description":"Only when the script couldn't read LinkedIn. Such a Sync doesn't count towards when the next is due.","properties":{` +
			`"kind":{"type":"string","enum":["session_expired","other"]},` +
			`"text":{"type":"string","description":"For other: what went wrong."}},` +
			`"required":["kind"]},` +
			`"stoppedEarly":{"type":"boolean","description":"On a Sync's first batch only: true when the script stopped before reading every thread it had to, so that the next Sync reads the threads this one may not have reached."}}}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.recordTool(ctx, arguments).Get()
		},
	}}
}

func (s *SyncsService) statusTool(ctx context.Context, _ json.RawMessage) mo.Result[any] {
	loc, err := s.core.OwnerTimeZone(ctx)
	if err != nil {
		return mo.Err[any](err)
	}
	latest, err := s.syncs.LatestRead(ctx, syncsPerDay).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	conversations, err := s.conversations.Threads(ctx).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	threads := make([]model.ThreadJSON, 0, len(conversations))
	for _, c := range conversations {
		threads = append(threads, model.ThreadJSON{ThreadID: c.ThreadID, Newest: c.Newest, Ignored: c.Ignored})
	}
	return mo.Ok[any](model.SyncStatusJSON{
		Due:         due(s.core.Now().In(loc), latest),
		Since:       syncSince,
		Threads:     threads,
		ReadThrough: readThrough(latest),
	})
}

// readThrough is whether the newest Sync that read LinkedIn didn't stop early; see info.md.
func readThrough(latest []model.Sync) bool {
	return len(latest) == 0 || !latest[0].StoppedEarly
}

// due is at now in the Owner Time Zone, given the newest syncsPerDay Syncs that read LinkedIn, newest first.
func due(now time.Time, latest []model.Sync) bool {
	if now.Hour() < firstSyncHour {
		return false
	}
	if len(latest) > 0 && now.Sub(latest[0].At) < syncGap {
		return false
	}
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if len(latest) == syncsPerDay && !latest[syncsPerDay-1].At.Before(startOfDay) {
		return false
	}
	return true
}

func (s *SyncsService) recordTool(ctx context.Context, args json.RawMessage) mo.Result[any] {
	var j model.RecordSyncJSON
	if err := json.Unmarshal(args, &j); err != nil {
		return mo.Err[any](fmt.Errorf("the arguments aren't a Sync: %w", err))
	}
	// Check everything first, so a refused Sync stores nothing and the script can send it again.
	updates, problem, err := fromRecordSyncJSON(j)
	if err != nil {
		return mo.Err[any](err)
	}
	// A new Sync's id is chosen now, so that its messages and Items record it, and stored after them.
	id, isNew := bson.NewObjectID(), j.Sync == ""
	if !isNew {
		if id, err = s.batchOf(ctx, j.Sync).Get(); err != nil {
			return mo.Err[any](err)
		}
	}
	stored := 0
	for _, update := range updates {
		for i := range update.Messages {
			update.Messages[i].SyncID = id
		}
		added, err := s.conversations.AddMessages(ctx, update).Get()
		if err != nil {
			return mo.Err[any](err)
		}
		stored += added.Stored
		if err := s.queue(ctx, added, id); err != nil {
			return mo.Err[any](err)
		}
		// After queueing, so that a retried Sync, which skips the messages now held, has only this left to do.
		if id, ok := added.RecruiterID.Get(); ok && update.Person.ProfileURL != "" {
			if err := s.recruiters.GiveProfileURL(ctx, id, update.Person.ProfileURL).Error(); err != nil {
				return mo.Err[any](err)
			}
		}
	}
	if isNew {
		err = s.syncs.Insert(ctx, model.Sync{ID: id, At: s.core.Now(), Threads: len(updates), Problem: problem, StoppedEarly: j.StoppedEarly}).Error()
	} else {
		err = s.syncs.AddThreads(ctx, id, len(updates)).Error()
	}
	if err != nil {
		return mo.Err[any](err)
	}
	if stored > 0 {
		s.scheduledTask.Wake(ctx)
	}
	return mo.Ok[any](model.RecordedSyncJSON{Sync: id.Hex(), Stored: stored})
}

// batchOf checks that sync, the id a later batch sends, is a Sync of the same run, so a later run that sends an old
// id still counts.
func (s *SyncsService) batchOf(ctx context.Context, sync string) mo.Result[bson.ObjectID] {
	id, err := careerutils.ID("Sync", sync).Get()
	if err != nil {
		return mo.Err[bson.ObjectID](err)
	}
	found, err := s.syncs.Read(ctx, id).Get()
	if errors.Is(err, coreutils.ErrNotFound) {
		return mo.Err[bson.ObjectID](fmt.Errorf("no Sync that read LinkedIn has the id %q: send the first batch without sync", sync))
	}
	if err != nil {
		return mo.Err[bson.ObjectID](err)
	}
	if s.core.Now().Sub(found.At) > syncBatchWindow {
		return mo.Err[bson.ObjectID](fmt.Errorf("sync %s started over %.0f minutes ago: a new run sends its first batch without sync", sync, syncBatchWindow.Minutes()))
	}
	return mo.Ok(found.ID)
}

// queue sorts a Conversation not filed yet, or answers its Recruiter's new message.
func (s *SyncsService) queue(ctx context.Context, added model.Added, syncID bson.ObjectID) error {
	switch {
	case added.Stored == 0 || added.Ignored:
		return nil
	case added.RecruiterID.IsAbsent():
		return s.work.Add(ctx, model.ItemSort, added.ConversationID, syncID, s.core.Now()).Error()
	case added.FromOther:
		return s.work.Add(ctx, model.ItemReply, added.ConversationID, syncID, s.core.Now()).Error()
	}
	return nil
}

// fromRecordSyncJSON is the only check: the Tool's input schema isn't enforced.
func fromRecordSyncJSON(j model.RecordSyncJSON) ([]model.ThreadUpdate, mo.Option[model.SyncProblem], error) {
	problem := mo.None[model.SyncProblem]()
	if j.StoppedEarly && j.Sync != "" {
		return nil, mo.None[model.SyncProblem](), errors.New("stoppedEarly is sent with a Sync's first batch, which starts it: send it without sync")
	}
	if j.StoppedEarly && j.Problem.IsPresent() {
		return nil, mo.None[model.SyncProblem](), errors.New("stoppedEarly is sent with the threads a Sync read, not with its problem, which says so already")
	}
	if p, ok := j.Problem.Get(); ok {
		if j.Sync != "" {
			return nil, mo.None[model.SyncProblem](), errors.New("a problem is a Sync of its own: send it without sync")
		}
		if p.Kind != model.ProblemSessionExpired && p.Kind != model.ProblemOther {
			return nil, mo.None[model.SyncProblem](), fmt.Errorf("problem.kind must be %s or %s", model.ProblemSessionExpired, model.ProblemOther)
		}
		problem = mo.Some(model.SyncProblem{Kind: p.Kind, Text: p.Text})
	}
	updates := make([]model.ThreadUpdate, 0, len(j.Threads))
	for _, t := range j.Threads {
		if t.ThreadID == "" {
			return nil, mo.None[model.SyncProblem](), errors.New("every thread needs its threadId")
		}
		update := model.ThreadUpdate{
			ThreadID: t.ThreadID,
			URL:      t.URL,
			Person:   model.Person{Name: t.Person.Name, ProfileURL: strings.TrimSpace(t.Person.ProfileURL)},
		}
		for _, m := range t.Messages {
			if m.From != model.MessageFromOwner && m.From != model.MessageFromOther {
				return nil, mo.None[model.SyncProblem](), fmt.Errorf("thread %s: a message's from must be %s or %s", t.ThreadID, model.MessageFromOwner, model.MessageFromOther)
			}
			if m.SentAt.IsZero() {
				return nil, mo.None[model.SyncProblem](), fmt.Errorf("thread %s: every message needs its sentAt", t.ThreadID)
			}
			update.Messages = append(update.Messages, model.Message{LinkedInID: m.ID, From: m.From, SentAt: m.SentAt, Text: m.Text})
		}
		updates = append(updates, update)
	}
	return updates, problem, nil
}
