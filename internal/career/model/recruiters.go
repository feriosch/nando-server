package model

import (
	"context"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Recruiter is a person who contacts the Owner about roles, from an agency or from the hiring Company itself.
type Recruiter struct {
	ID           bson.ObjectID `bson:"_id,omitempty"`
	Name         string        `bson:"name"`
	ProfileURL   string        `bson:"profileUrl"`
	Kind         string        `bson:"kind"`
	Organisation string        `bson:"organisation"` // their agency or Company, by name
	// Emails are the addresses their filed Gmail threads came from, lowercase (ADR 0010).
	Emails []string `bson:"emails,omitempty"`
}

const (
	RecruiterAgency  = "agency"
	RecruiterInHouse = "in_house"
)

type RecruitersRepository interface {
	Insert(ctx context.Context, recruiter Recruiter) mo.Result[Recruiter]
	GetByID(ctx context.Context, id bson.ObjectID) mo.Result[Recruiter]
	// GiveProfileURL leaves a profileUrl they have as it is.
	GiveProfileURL(ctx context.Context, id bson.ObjectID, url string) mo.Result[bool]
	// AddEmail takes email from any other Recruiter.
	AddEmail(ctx context.Context, id bson.ObjectID, email string) mo.Result[bool]
	RemoveEmail(ctx context.Context, id bson.ObjectID, email string) mo.Result[Recruiter]
	ByEmail(ctx context.Context, email string) mo.Result[Recruiter]
	// Search is by name or organisation containing query, ignoring case, by profileUrl, or by email.
	Search(ctx context.Context, query string) mo.Result[[]Recruiter]
}

type RecruiterJSON struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	ProfileURL   string   `json:"profileUrl"`
	Kind         string   `json:"kind"`
	Organisation string   `json:"organisation"`
	Emails       []string `json:"emails"`
}

// FiledJSON is what career_file_conversation answers.
type FiledJSON struct {
	Conversation ConversationJSON `json:"conversation"`
	Recruiter    RecruiterJSON    `json:"recruiter"`
}

type RecruiterRefJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type RecruiterPageJSON struct {
	RecruiterJSON
	Conversations []RecruiterPageConversationJSON `json:"conversations"` // newest first
}
