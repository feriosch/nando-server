package service

import (
	"context"
	"log"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/feriosch/nando-server/internal/career/model"
)

// See info.md.
const (
	fadesAfter    = 30 * 24 * time.Hour
	lateAfter     = 30 * 24 * time.Hour
	followUpAfter = 14 * 24 * time.Hour
)

// TickRulesService applies, at every tick, the rules that need no model.
type TickRulesService struct {
	opportunities model.OpportunitiesRepository
	conversations model.ConversationsRepository
	work          model.WorkRepository
	now           func() time.Time
}

func NewTickRules(opportunities model.OpportunitiesRepository, conversations model.ConversationsRepository, work model.WorkRepository,
	now func() time.Time) *TickRulesService {
	return &TickRulesService{opportunities: opportunities, conversations: conversations, work: work, now: now}
}

func (s *TickRulesService) Apply(ctx context.Context) error {
	if err := s.makeLate(ctx); err != nil {
		return err
	}
	open, err := s.opportunities.Open(ctx).Get()
	if err != nil {
		return err
	}
	for _, o := range open {
		if err := s.fadeOrFollowUp(ctx, o); err != nil {
			return err
		}
	}
	return nil
}

// fadeOrFollowUp fades the open Opportunity o, or queues its follow-ups; see info.md.
func (s *TickRulesService) fadeOrFollowUp(ctx context.Context, o model.Opportunity) error {
	var filed []model.Conversation
	if id, ok := o.RecruiterID.Get(); ok {
		var err error
		if filed, err = s.conversations.ByRecruiter(ctx, id).Get(); err != nil {
			return err
		}
	}
	now := s.now()
	last := o.UpdatedAt
	for _, c := range filed {
		if c.Newest.After(last) {
			last = c.Newest
		}
	}
	if now.Sub(last) >= fadesAfter {
		faded, err := s.opportunities.Fade(ctx, o).Get()
		if faded {
			log.Printf("career: the Opportunity %s had no message or change since %s, so it faded", o.ID.Hex(), last.Format(time.RFC3339))
		}
		return err
	}
	if o.Stage != model.StageInProcess && o.Stage != model.StageOffer {
		return nil
	}
	for _, c := range filed {
		ownerLast, ok := ownersLastWord(c)
		// Over lateAfter, makeLate would drop the follow-up at the next tick.
		if !ok || now.Sub(ownerLast) < followUpAfter || now.Sub(ownerLast) > lateAfter || !followedUpBefore(c, ownerLast) {
			continue
		}
		// The Item first: if marking the message then fails, the open Item isn't added twice at the next tick.
		if err := s.work.Add(ctx, model.ItemFollowUp, c.ID, bson.ObjectID{}, now).Error(); err != nil {
			return err
		}
		if err := s.conversations.MarkFollowedUp(ctx, c.ID, ownerLast).Error(); err != nil {
			return err
		}
	}
	return nil
}

// ownersLastWord is when the Owner last wrote in c, if c is waiting on the Recruiter. A Suggested Reply marked
// replied counts as their last message, sent at the mark.
func ownersLastWord(c model.Conversation) (time.Time, bool) {
	if reply, ok := c.SuggestedReply.Get(); ok {
		return reply.MarkedRepliedAt, !reply.MarkedRepliedAt.IsZero()
	}
	last, ok := lastMessage(c)
	return last.SentAt, ok && last.From == model.MessageFromOwner
}

// followedUpBefore is also true when no follow_up Item was ever queued.
func followedUpBefore(c model.Conversation, sentAt time.Time) bool {
	return c.FollowedUp.Truncate(time.Millisecond).Before(sentAt.Truncate(time.Millisecond))
}

func lastMessage(c model.Conversation) (model.Message, bool) {
	if len(c.Messages) == 0 {
		return model.Message{}, false
	}
	last := c.Messages[0]
	for _, m := range c.Messages[1:] {
		if m.SentAt.After(last.SentAt) {
			last = m
		}
	}
	return last, true
}

// makeLate turns late every answer to a message older than lateAfter, and drops a follow-up to one; see info.md.
func (s *TickRulesService) makeLate(ctx context.Context) error {
	now := s.now()
	stale, err := s.conversations.WithWaitingReplyBefore(ctx, now.Add(-lateAfter)).Get()
	if err != nil {
		return err
	}
	for _, c := range stale {
		reply := c.SuggestedReply.MustGet()
		if reply.Kind == model.ReplyFollowUp {
			dropped, err := s.conversations.DropReply(ctx, c.ID, reply).Get()
			if dropped {
				log.Printf("career: the follow-up in Conversation %s answered a message from %s, so it was dropped",
					c.ID.Hex(), reply.Answers.Format(time.RFC3339))
			}
			if err != nil {
				return err
			}
			continue
		}
		// Queued only if turned late: a reply the run rewrote meanwhile isn't sent back to be rewritten again.
		late, err := s.conversations.MakeReplyLate(ctx, c.ID, reply).Get()
		if err != nil {
			return err
		}
		if !late {
			continue
		}
		if err := s.work.Add(ctx, model.ItemLateReply, c.ID, bson.ObjectID{}, now).Error(); err != nil {
			return err
		}
	}
	return nil
}
