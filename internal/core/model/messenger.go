package model

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Assistant is Claude in one of the Owner's chats, looking after one Module or Core (ADR 0008).
type Assistant struct {
	Name string // unique, such as career
}

const CoreAssistant = "core"

type MessageFrom string

const (
	FromOwner     MessageFrom = "owner"
	FromAssistant MessageFrom = "assistant"
	FromNando     MessageFrom = "nando" // a Notification that asks for work
)

type MessageState string

const (
	MessageWaiting  MessageState = "waiting"
	MessageAnswered MessageState = "answered"
	MessageFailed   MessageState = "failed" // claimed MaxClaims times, never answered
)

type Photo struct {
	ID     string `bson:"id"` // Telegram's file_id
	Width  int    `bson:"width"`
	Height int    `bson:"height"`
}

type File struct {
	ID   string `bson:"id"` // Telegram's file_id
	Name string `bson:"name"`
	Size int64  `bson:"size"` // in bytes
}

type TalkMessage struct {
	From              MessageFrom  `bson:"from"`
	At                time.Time    `bson:"at"`
	Text              string       `bson:"text"`
	Photos            []Photo      `bson:"photos,omitempty"`
	Files             []File       `bson:"files,omitempty"`
	Note              string       `bson:"note,omitempty"`    // for later runs, never sent to the Owner
	TelegramMessageID int64        `bson:"telegramMessageId"` // in the Owner's chat with the bot
	State             MessageState `bson:"state,omitempty"`   // empty on an Assistant's messages
}

// Talk is the running exchange between the Owner and one Assistant.
type Talk struct {
	ID           bson.ObjectID `bson:"_id,omitempty"`
	Version      int           `bson:"version,omitempty"` // goes up with each change
	Assistant    string        `bson:"assistant"`
	Open         bool          `bson:"open"`              // one per Assistant
	Summary      string        `bson:"summary,omitempty"` // of the Talk this one replaced, if any
	Notes        []string      `bson:"notes,omitempty"`   // carried over from that Talk, oldest first
	Messages     []TalkMessage `bson:"messages"`
	ClaimedUntil time.Time     `bson:"claimedUntil,omitempty"` // zero if never claimed
	Claims       int           `bson:"claims,omitempty"`       // since the last reply
	ClaimedUpTo  int64         `bson:"claimedUpTo,omitempty"`  // last message the claim answers, by Telegram ID
	NoticedFor   int64         `bson:"noticedFor,omitempty"`   // oldest message waiting when the Owner was last told no run started
}

// LastWaitableMessageID is the Telegram ID of the Owner's or Nando's latest message, or 0.
func (t Talk) LastWaitableMessageID() int64 {
	var id int64
	for _, m := range t.Messages {
		if m.From == FromOwner || m.From == FromNando {
			id = max(id, m.TelegramMessageID)
		}
	}
	return id
}

func (t Talk) OldestWaiting() (TalkMessage, bool) {
	for _, m := range t.Messages {
		if m.State == MessageWaiting {
			return m, true
		}
	}
	return TalkMessage{}, false
}

func (t Talk) Waiting() bool {
	for _, m := range t.Messages {
		if m.State == MessageWaiting {
			return true
		}
	}
	return false
}

// MaxClaims is how many claims waiting messages get before they fail.
const MaxClaims = 3

func (t Talk) Claimable(now time.Time) bool {
	return t.Waiting() && !t.ClaimedUntil.After(now) && t.Claims < MaxClaims
}

// ErrTalkChanged means read the Talk again and redo the change.
var ErrTalkChanged = errors.New("the Talk changed since it was read")

type TalksRepository interface {
	// Open returns an empty Talk if assistant has none.
	Open(ctx context.Context, assistant string) mo.Result[Talk]
	// AddMessage opens a Talk if there is none.
	AddMessage(ctx context.Context, assistant string, m TalkMessage) mo.Result[bool]
	// Save returns ErrTalkChanged if the Talk changed since it was read.
	Save(ctx context.Context, talk Talk) mo.Result[bool]
	// Insert returns ErrTalkChanged if the Assistant already has an open Talk.
	Insert(ctx context.Context, talk Talk) mo.Result[bool]
	// MarkUpdate is Ok(false) if the bot already had the update.
	MarkUpdate(ctx context.Context, assistant string, updateID int64, expiresAt time.Time) mo.Result[bool]
	// UnmarkUpdate lets Telegram's re-delivery of the update be kept.
	UnmarkUpdate(ctx context.Context, assistant string, updateID int64) mo.Result[bool]
}
