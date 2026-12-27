package model

import (
	"context"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Item is one thing the cloud run has to do for a Conversation.
type Item struct {
	ID             bson.ObjectID `bson:"_id,omitempty"`
	Kind           string        `bson:"kind"`
	ConversationID bson.ObjectID `bson:"conversationId"`
	State          string        `bson:"state"`
	Open           bool          `bson:"open"` // while waiting or claimed
	ClaimedUntil   time.Time     `bson:"claimedUntil,omitempty"`
	SyncID         bson.ObjectID `bson:"syncId,omitempty"` // the Sync that queued it, if one did
	Claims         int           `bson:"claims"`
	CreatedAt      time.Time     `bson:"createdAt"`
	UpdatedAt      time.Time     `bson:"updatedAt"`
}

const (
	ItemSort      = "sort"
	ItemReply     = "reply"
	ItemLateReply = "late_reply"
	ItemFollowUp  = "follow_up"
)

var ItemKinds = []string{ItemSort, ItemReply, ItemLateReply, ItemFollowUp}

const (
	ItemWaiting = "waiting"
	ItemClaimed = "claimed"
	ItemDone    = "done"
	ItemFailed  = "failed"
)

type WorkRepository interface {
	// Add does nothing while the Conversation has an open Item of kind. A zero syncID is none.
	Add(ctx context.Context, kind string, conversationID, syncID bson.ObjectID, now time.Time) mo.Result[bool]
	AnyOpenFromSync(ctx context.Context, syncID bson.ObjectID) mo.Result[bool]
	// ClaimNext claims the oldest claimable Item until claimedUntil, or is Core's utils.ErrNotFound.
	ClaimNext(ctx context.Context, now, claimedUntil time.Time, maxClaims int) mo.Result[Item]
	// FailUnfinished fails the Items whose last claim lapsed after maxClaims claims, and returns them: on an error
	// too, those failed before it, so that they are still logged.
	FailUnfinished(ctx context.Context, now time.Time, maxClaims int) ([]Item, error)
	AnyClaimable(ctx context.Context, now time.Time, maxClaims int) mo.Result[bool]
	// AnyClaimed is whether an Item is claimed until after now.
	AnyClaimed(ctx context.Context, now time.Time) mo.Result[bool]
	// Complete marks done the Conversation's open Items of kinds.
	Complete(ctx context.Context, conversationID bson.ObjectID, kinds []string, now time.Time) mo.Result[bool]
}

// WorkJSON is what career_list_work answers.
type WorkJSON struct {
	Items     []ItemJSON           `json:"items"`
	Looking   bool                 `json:"looking"`
	Profile   string               `json:"profile"`   // the Career Profile, as Markdown
	LiveSince mo.Option[time.Time] `json:"liveSince"` // the first Sync: nothing before it becomes an Opportunity
}

type ItemJSON struct {
	ID           string                 `json:"id"`
	Kind         string                 `json:"kind"`
	Conversation ConversationJSON       `json:"conversation"`
	Recruiter    *RecruiterWithWorkJSON `json:"recruiter"` // null while the Conversation isn't filed
}

type RecruiterWithWorkJSON struct {
	RecruiterJSON
	Conversations []ConversationJSON `json:"conversations"`
	Opportunities []OpportunityJSON  `json:"opportunities"`
}
