package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// GmailFiling is what a Gmail Filing changed on one thread (ADR 0011).
type GmailFiling struct {
	ID       string               `bson:"_id"`
	Day      Day                  `bson:"day"`
	At       time.Time            `bson:"at"` // retention counts from it
	ThreadID string               `bson:"threadId"`
	Subject  string               `bson:"subject"`
	From     string               `bson:"from"`
	Added    []GmailLabel         `bson:"added"`
	Removed  []GmailLabel         `bson:"removed"` // INBOX here means archived
	Starred  bool                 `bson:"starred"`
	Reason   string               `bson:"reason"`
	UndoneAt mo.Option[time.Time] `bson:"undoneAt,omitempty"` // None if not undone
}

type GmailLabel struct {
	ID   string `bson:"id" json:"id"`
	Name string `bson:"name" json:"name"`
}

// GmailFilingsFilter includes both Days. Query is in the subject, sender or reason.
type GmailFilingsFilter struct {
	From, To Day
	Query    string
}

type GmailFilingsPage struct {
	Filings []GmailFiling
	More    bool // the filter picks older ones too
}

type GmailFilingsRepository interface {
	Add(ctx context.Context, filings []GmailFiling) mo.Result[bool]
	// List returns the newest limit entries, oldest first.
	List(ctx context.Context, filter GmailFilingsFilter, limit int) mo.Result[GmailFilingsPage]
	// MarkUndone changes nothing if the entry is already undone.
	MarkUndone(ctx context.Context, id string, at time.Time) mo.Result[GmailFiling]
	DeleteBefore(ctx context.Context, t time.Time) mo.Result[bool]
}

type GmailFilingJSON struct {
	ID       string       `json:"id"`
	Day      Day          `json:"day"`
	ThreadID string       `json:"threadId"`
	Subject  string       `json:"subject"`
	From     string       `json:"from"`
	Added    []GmailLabel `json:"added"`
	Removed  []GmailLabel `json:"removed"`
	Starred  bool         `json:"starred"`
	Reason   string       `json:"reason"`
	Undone   bool         `json:"undone"`
}

func (f GmailFiling) JSON() GmailFilingJSON {
	return GmailFilingJSON{
		ID: f.ID, Day: f.Day, ThreadID: f.ThreadID, Subject: f.Subject, From: f.From,
		Added: f.Added, Removed: f.Removed, Starred: f.Starred, Reason: f.Reason, Undone: f.UndoneAt.IsPresent(),
	}
}
