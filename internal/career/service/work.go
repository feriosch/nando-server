package service

import (
	"context"
	"encoding/json"
	"errors"
	"log"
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
	claimAtOnce = 5
	claimFor    = 15 * time.Minute
	maxClaims   = 3
)

// WorkService serves the Tool the cloud run works through its Items with.
type WorkService struct {
	scheduledTask *coreutils.ScheduledTask
	work          model.WorkRepository
	conversations model.ConversationsRepository
	recruiters    model.RecruitersRepository
	opportunities *OpportunitiesService
	settings      *SettingsService
	profile       model.ProfileRepository
	syncs         model.SyncsRepository
	now           func() time.Time
}

func NewWork(scheduledTask *coreutils.ScheduledTask, work model.WorkRepository, conversations model.ConversationsRepository, recruiters model.RecruitersRepository,
	opportunities *OpportunitiesService, settings *SettingsService, profile model.ProfileRepository, syncs model.SyncsRepository, now func() time.Time) *WorkService {
	return &WorkService{
		scheduledTask: scheduledTask, work: work, conversations: conversations, recruiters: recruiters,
		opportunities: opportunities, settings: settings, profile: profile, syncs: syncs, now: now,
	}
}

func (s *WorkService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "career_list_work",
		Description: "For the cloud run: claims up to 5 Items of work for 15 minutes, oldest first. " +
			"A sort Item is a Conversation not sorted yet: ignore it with career_ignore_thread if it isn't about a role, " +
			"or file it under its Recruiter with career_file_conversation. " +
			"A reply Item is a filed Conversation with a new message from its Recruiter: update their Opportunities, " +
			"and write the Owner's answer with career_set_suggested_reply. " +
			"A late_reply Item is a Suggested Reply to a message over 30 days old: rewrite it as kind late, apologising for the delay. " +
			"A follow_up Item is a Conversation whose Opportunity has waited 14 days on the Recruiter after the Owner's message: write a follow_up. " +
			"Each Item comes with its Conversation's messages, and its Recruiter, if filed. " +
			"The answer also has whether the Owner is Looking, the Career Profile, and liveSince, the time of the first Sync: " +
			"nothing from before it becomes an Opportunity. Call this again until it answers no Items. " +
			"Answers {\"items\": [{\"id\", \"kind\", \"conversation\"}], \"looking\", \"profile\", \"liveSince\"}.",
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.listTool(ctx, arguments).Get()
		},
	}}
}

func (s *WorkService) listTool(ctx context.Context, _ json.RawMessage) mo.Result[any] {
	if err := s.failUnfinished(ctx); err != nil {
		return mo.Err[any](err)
	}
	items := []model.ItemJSON{}
	for len(items) < claimAtOnce {
		now := s.now()
		item, err := s.work.ClaimNext(ctx, now, now.Add(claimFor), maxClaims).Get()
		if errors.Is(err, coreutils.ErrNotFound) {
			break
		}
		if err != nil {
			return mo.Err[any](err)
		}
		conversation, err := s.conversations.GetByID(ctx, item.ConversationID).Get()
		if err != nil {
			return mo.Err[any](err)
		}
		j := model.ItemJSON{ID: item.ID.Hex(), Kind: item.Kind, Conversation: careerutils.ToConversationJSON(conversation)}
		if id, ok := conversation.RecruiterID.Get(); ok {
			if j.Recruiter, err = s.recruiterWithWork(ctx, id, conversation.ID).Get(); err != nil {
				return mo.Err[any](err)
			}
		}
		items = append(items, j)
	}
	if len(items) == 0 {
		s.scheduledTask.RunStopped(ctx)
	} else {
		s.scheduledTask.RunWorking(ctx)
	}
	settings, err := s.settings.Settings(ctx).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	profile, err := s.profile.Find(ctx).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	liveSince := mo.None[time.Time]()
	first, err := s.syncs.FirstRead(ctx).Get()
	if err == nil {
		liveSince = mo.Some(first.At)
	} else if !errors.Is(err, coreutils.ErrNotFound) {
		return mo.Err[any](err)
	}
	return mo.Ok[any](model.WorkJSON{Items: items, Looking: settings.Looking, Profile: profile, LiveSince: liveSince})
}

// recruiterWithWork leaves out the Conversation of the Item item.
func (s *WorkService) recruiterWithWork(ctx context.Context, id, item bson.ObjectID) mo.Result[*model.RecruiterWithWorkJSON] {
	recruiter, err := s.recruiters.GetByID(ctx, id).Get()
	if err != nil {
		return mo.Err[*model.RecruiterWithWorkJSON](err)
	}
	filed, err := s.conversations.ByRecruiter(ctx, id).Get()
	if err != nil {
		return mo.Err[*model.RecruiterWithWorkJSON](err)
	}
	brought, err := s.opportunities.ByRecruiter(ctx, id).Get()
	if err != nil {
		return mo.Err[*model.RecruiterWithWorkJSON](err)
	}
	j := &model.RecruiterWithWorkJSON{RecruiterJSON: careerutils.ToRecruiterJSON(recruiter), Conversations: []model.ConversationJSON{}, Opportunities: brought}
	for _, c := range filed {
		if c.ID != item {
			j.Conversations = append(j.Conversations, careerutils.ToConversationJSON(c))
		}
	}
	return mo.Ok(j)
}

// RunAtTick sets aside the Items no run could do, and wakes the scheduled task while others wait.
func (s *WorkService) RunAtTick(ctx context.Context) error {
	if err := s.failUnfinished(ctx); err != nil {
		return err
	}
	return s.scheduledTask.WakeAtTick(ctx)
}

// WorkQueue is for Core's utils.NewScheduledTask.
func WorkQueue(work model.WorkRepository) coreutils.Queue {
	return workQueue{work}
}

type workQueue struct {
	work model.WorkRepository
}

func (q workQueue) AnyClaimable(ctx context.Context, now time.Time) (bool, error) {
	return q.work.AnyClaimable(ctx, now, maxClaims).Get()
}

func (q workQueue) AnyClaimed(ctx context.Context, now time.Time) (bool, error) {
	return q.work.AnyClaimed(ctx, now).Get()
}

// failUnfinished logs each Item it set aside, also when it then fails.
func (s *WorkService) failUnfinished(ctx context.Context) error {
	failed, err := s.work.FailUnfinished(ctx, s.now(), maxClaims)
	for _, item := range failed {
		log.Printf("career: no run did the %s item %s for the Conversation %s in %d claims, so it is set aside as failed",
			item.Kind, item.ID.Hex(), item.ConversationID.Hex(), item.Claims)
	}
	return err
}
