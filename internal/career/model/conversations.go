package model

import (
	"context"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Conversation is one thread between the Owner and one other person, on LinkedIn or in Gmail (ADR 0010).
type Conversation struct {
	ID       bson.ObjectID `bson:"_id,omitempty"`
	Channel  string        `bson:"channel,omitempty"` // empty for LinkedIn
	ThreadID string        `bson:"threadId"`          // LinkedIn's or Gmail's
	Subject  string        `bson:"subject,omitempty"` // a Gmail thread's
	URL      string        `bson:"url"`
	Person   Person        `bson:"person"`
	Messages []Message     `bson:"messages"`
	Newest   time.Time     `bson:"newest"`  // when the newest message Nando holds was sent
	Ignored  bool          `bson:"ignored"` // not about a role: it keeps no messages
	// RecruiterID is the Recruiter it is filed under, if it is filed.
	RecruiterID    mo.Option[bson.ObjectID]  `bson:"recruiterId,omitempty"`
	SuggestedReply mo.Option[SuggestedReply] `bson:"suggestedReply,omitempty"`
	// FollowedUp is when the Owner's message that a follow_up Item was last queued for was sent.
	FollowedUp time.Time `bson:"followedUp,omitempty"`
}

// SuggestedReply is Claude's draft of the Owner's next message in a Conversation.
type SuggestedReply struct {
	Text      string         `bson:"text"`
	Language  string         `bson:"language"`
	Kind      string         `bson:"kind"`
	Answers   time.Time      `bson:"answers"` // when the message it answers was sent
	Notes     []LanguageNote `bson:"notes"`
	WrittenAt time.Time      `bson:"writtenAt"`
	// SyncID is the Sync that brought the message it answers, so its Notification knows it led to an answer.
	SyncID          bson.ObjectID `bson:"syncId,omitempty"`
	MarkedRepliedAt time.Time     `bson:"markedRepliedAt,omitempty"`
}

// LanguageNote is a mistake in the Owner's last message: what they wrote, what is natural, and why.
type LanguageNote struct {
	Wrote   string `bson:"wrote" json:"wrote"`
	Natural string `bson:"natural" json:"natural"`
	Why     string `bson:"why" json:"why"`
}

const (
	ReplyAnswer   = "answer"
	ReplyFollowUp = "follow_up"
	ReplyLate     = "late"
)

// WaitingReplyKinds are the kinds a Recruiter waits on, which can turn late.
var WaitingReplyKinds = []string{ReplyAnswer, ReplyFollowUp}

const MaxLanguageNotes = 3

type Person struct {
	Name       string `bson:"name"`
	ProfileURL string `bson:"profileUrl"`
	Email      string `bson:"email,omitempty"` // a Gmail thread's sender's
}

const (
	ChannelLinkedIn = "linkedin" // never stored
	ChannelGmail    = "gmail"
)

type Message struct {
	LinkedInID  string        `bson:"linkedInId,omitempty"`
	GmailID     string        `bson:"gmailId,omitempty"`
	Attachments []string      `bson:"attachments,omitempty"` // only their names (ADR 0010)
	From        string        `bson:"from"`
	SentAt      time.Time     `bson:"sentAt"`
	Text        string        `bson:"text"`
	SyncID      bson.ObjectID `bson:"syncId,omitempty"`
}

const (
	MessageFromOwner = "owner"
	MessageFromOther = "other"
)

// ThreadUpdate is what one Sync brought for one thread.
type ThreadUpdate struct {
	Channel  string
	Subject  string
	ThreadID string
	URL      string
	Person   Person
	Messages []Message
}

// Added is what a Sync's messages did to one Conversation.
type Added struct {
	ConversationID bson.ObjectID
	Stored         int // new messages
	RecruiterID    mo.Option[bson.ObjectID]
	Ignored        bool // so nothing was stored
	FromOther      bool // a stored message is the other person's
}

type ConversationsRepository interface {
	// AddMessages makes the thread's Conversation if it is new.
	AddMessages(ctx context.Context, update ThreadUpdate) mo.Result[Added]
	GetByID(ctx context.Context, id bson.ObjectID) mo.Result[Conversation]
	// Ignore deletes everything but its thread ID and newest message time.
	Ignore(ctx context.Context, id bson.ObjectID) mo.Result[Conversation]
	// File is Core's utils.ErrNotFound for an ignored one too.
	File(ctx context.Context, id, recruiterID bson.ObjectID) mo.Result[Conversation]
	ByRecruiter(ctx context.Context, recruiterID bson.ObjectID) mo.Result[[]Conversation]
	// WithSuggestedReply is the filed ones whose Suggested Reply is of kinds and not marked replied.
	WithSuggestedReply(ctx context.Context, kinds []string) mo.Result[[]Conversation]
	// SetSuggestedReply is Core's utils.ErrNotFound for an ignored one too.
	SetSuggestedReply(ctx context.Context, id bson.ObjectID, reply SuggestedReply) mo.Result[Conversation]
	// Threads is the LinkedIn ones, without their messages.
	Threads(ctx context.Context) mo.Result[[]Conversation]
	// GmailThreads is the Gmail ones, without their messages.
	GmailThreads(ctx context.Context) mo.Result[[]Conversation]
	// WithWaitingReplyBefore is those whose waiting reply, not marked replied, answers a message sent before before.
	WithWaitingReplyBefore(ctx context.Context, before time.Time) mo.Result[[]Conversation]
	// AnyAnswerFromSync is whether an answer not marked replied answers a message the Sync brought.
	AnyAnswerFromSync(ctx context.Context, syncID bson.ObjectID) mo.Result[bool]
	// WaitingRecruiters counts the Recruiters with a waiting reply, not marked replied, to a message sent since since.
	WaitingRecruiters(ctx context.Context, since time.Time) mo.Result[int]
	MarkFollowedUp(ctx context.Context, id bson.ObjectID, sentAt time.Time) mo.Result[bool]
	// MakeReplyLate and DropReply do nothing if the reply changed since it was read or is marked replied, and are
	// whether they did it.
	MakeReplyLate(ctx context.Context, id bson.ObjectID, reply SuggestedReply) mo.Result[bool]
	DropReply(ctx context.Context, id bson.ObjectID, reply SuggestedReply) mo.Result[bool]
	// MarkReplied does nothing if the reply is marked already or changed since it was read.
	MarkReplied(ctx context.Context, id bson.ObjectID, reply SuggestedReply, at time.Time) mo.Result[bool]
	UnmarkReplied(ctx context.Context, id bson.ObjectID) mo.Result[bool]
}

type ConversationJSON struct {
	ID             string              `json:"id"`
	Channel        string              `json:"channel"` // linkedin or gmail
	ThreadID       string              `json:"threadId"`
	Subject        string              `json:"subject,omitempty"`
	URL            string              `json:"url"`
	Person         PersonJSON          `json:"person"`
	Messages       []MessageJSON       `json:"messages"`
	Ignored        bool                `json:"ignored"`
	RecruiterID    *string             `json:"recruiterId"`
	SuggestedReply *SuggestedReplyJSON `json:"suggestedReply"`
}

type SuggestedReplyJSON struct {
	Text            string               `json:"text"`
	Language        string               `json:"language"`
	Kind            string               `json:"kind"`
	Answers         time.Time            `json:"answers"`
	Notes           []LanguageNote       `json:"notes"`
	WrittenAt       time.Time            `json:"writtenAt"`
	MarkedRepliedAt mo.Option[time.Time] `json:"markedRepliedAt"`
}

// RecruiterPageConversationJSON has the Conversation's last messages, oldest first.
type RecruiterPageConversationJSON struct {
	ID             string                  `json:"id"`
	Channel        string                  `json:"channel"`
	Subject        string                  `json:"subject,omitempty"`
	URL            string                  `json:"url"`
	Messages       []MessageJSON           `json:"messages"`
	SuggestedReply *RecruiterPageReplyJSON `json:"suggestedReply"`
}

type RecruiterPageReplyJSON struct {
	Text            string               `json:"text"`
	Language        string               `json:"language"`
	Kind            string               `json:"kind"`
	Notes           []LanguageNote       `json:"notes"`
	MarkedRepliedAt mo.Option[time.Time] `json:"markedRepliedAt"`
}
