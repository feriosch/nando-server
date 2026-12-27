package model

import (
	"context"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Opportunity is one role at one Company put to the Owner, from the first message about it until it closes.
type Opportunity struct {
	ID          bson.ObjectID            `bson:"_id,omitempty"`
	CompanyID   bson.ObjectID            `bson:"companyId"`
	Role        string                   `bson:"role"`
	RecruiterID mo.Option[bson.ObjectID] `bson:"recruiterId,omitempty"` // who brought it, if one did
	Stage       string                   `bson:"stage"`
	Outcome     string                   `bson:"outcome,omitempty"`    // once closed
	ClosedFrom  string                   `bson:"closedFrom,omitempty"` // the Stage a faded one reopens to
	Interest    string                   `bson:"interest"`
	FitNote     string                   `bson:"fitNote"`
	Details     string                   `bson:"details"`
	Pay         Pay                      `bson:"pay"`
	Conditions  Conditions               `bson:"conditions"`
	Perks       []string                 `bson:"perks"`
	Steps       []Step                   `bson:"steps"`
	CreatedAt   time.Time                `bson:"createdAt"`
	UpdatedAt   time.Time                `bson:"updatedAt"` // when it last changed through the Tools
}

// Pay is in JPY a year. Its pointers keep a 0 or false, which omitempty would drop from a mo.Option.
type Pay struct {
	FirstStated   *Salary `bson:"firstStated,omitempty"`
	Offered       *Salary `bson:"offered,omitempty"`
	BonusIncluded *bool   `bson:"bonusIncluded,omitempty"`
}

type Salary struct {
	Min int `bson:"min" json:"min"`
	Max int `bson:"max" json:"max"`
}

type Conditions struct {
	Remote          string `bson:"remote,omitempty"`
	OfficeDays      *int   `bson:"officeDays,omitempty"` // a pointer, as Pay's, to keep 0
	OfficeLocation  string `bson:"officeLocation,omitempty"`
	WorkingLanguage string `bson:"workingLanguage,omitempty"`
}

// Step is one dated event of an Opportunity's process.
type Step struct {
	ID    bson.ObjectID `bson:"_id"`
	Kind  string        `bson:"kind"`
	Date  string        `bson:"date"`           // YYYY-MM-DD in the Owner Time Zone
	Time  string        `bson:"time,omitempty"` // HH:MM, if known
	Notes string        `bson:"notes"`
}

const (
	StageIntroduced = "introduced"
	StageInProcess  = "in_process"
	StageOffer      = "offer"
	StageClosed     = "closed"
)

// Stages are in order: an Opportunity only moves right.
var Stages = []string{StageIntroduced, StageInProcess, StageOffer, StageClosed}

const (
	OutcomeAccepted  = "accepted"
	OutcomeDeclined  = "declined"
	OutcomeWithdrawn = "withdrawn"
	OutcomeRejected  = "rejected"
	OutcomeFaded     = "faded"
)

var Outcomes = []string{OutcomeAccepted, OutcomeDeclined, OutcomeWithdrawn, OutcomeRejected, OutcomeFaded}

const (
	InterestHigh   = "high"
	InterestNormal = "normal"
	InterestLow    = "low"
)

const (
	RemoteFull   = "remote"
	RemoteHybrid = "hybrid"
	RemoteOffice = "office"
)

const (
	LanguageJA    = "ja"
	LanguageEN    = "en"
	LanguageMixed = "mixed"
)

type OpportunitiesRepository interface {
	Insert(ctx context.Context, opportunity Opportunity) mo.Result[Opportunity]
	GetByID(ctx context.Context, id bson.ObjectID) mo.Result[Opportunity]
	Replace(ctx context.Context, opportunity Opportunity) mo.Result[bool]
	Delete(ctx context.Context, id bson.ObjectID) mo.Result[bool]
	ByRecruiter(ctx context.Context, recruiterID bson.ObjectID) mo.Result[[]Opportunity]
	ByCompany(ctx context.Context, companyID bson.ObjectID) mo.Result[[]Opportunity]
	// Search is by role containing query, ignoring case, or by Company.
	Search(ctx context.Context, query string, companyIDs []bson.ObjectID) mo.Result[[]Opportunity]
	// OpenWithStepOn is the open Opportunities with a Step on date, YYYY-MM-DD.
	OpenWithStepOn(ctx context.Context, date string) mo.Result[[]Opportunity]
	Open(ctx context.Context) mo.Result[[]Opportunity]
	// Fade closes o as faded unless it changed since it was read, and is whether it did.
	Fade(ctx context.Context, o Opportunity) mo.Result[bool]
}

// OpportunityJSON is an Opportunity in short, as lists show it.
type OpportunityJSON struct {
	ID          string         `json:"id"`
	Company     CompanyRefJSON `json:"company"`
	Role        string         `json:"role"`
	RecruiterID *string        `json:"recruiterId"`
	Stage       string         `json:"stage"`
	Outcome     *string        `json:"outcome"`
	Interest    string         `json:"interest"`
}

type FullOpportunityJSON struct {
	OpportunityJSON
	FitNote    string         `json:"fitNote"`
	Details    string         `json:"details"`
	Pay        PayJSON        `json:"pay"`
	Conditions ConditionsJSON `json:"conditions"`
	Perks      []string       `json:"perks"`
	Steps      []StepJSON     `json:"steps"`
	CreatedAt  time.Time      `json:"createdAt"`
	UpdatedAt  time.Time      `json:"updatedAt"`
}

type PayJSON struct {
	FirstStated   *Salary `json:"firstStated"`
	Offered       *Salary `json:"offered"`
	BonusIncluded *bool   `json:"bonusIncluded"`
}

type ConditionsJSON struct {
	Remote          *string `json:"remote"`
	OfficeDays      *int    `json:"officeDays"`
	OfficeLocation  string  `json:"officeLocation"`
	WorkingLanguage *string `json:"workingLanguage"`
}

type OpportunityDeletedJSON struct {
	Deleted string `json:"deleted"`
}

type StepJSON struct {
	ID    string  `json:"id"`
	Kind  string  `json:"kind"`
	Date  string  `json:"date"`
	Time  *string `json:"time"`
	Notes string  `json:"notes"`
}

type TopOpportunityJSON struct {
	ID       string         `json:"id"`
	Company  CompanyRefJSON `json:"company"`
	Role     string         `json:"role"`
	Stage    string         `json:"stage"`
	Interest string         `json:"interest"`
	NextStep *NextStepJSON  `json:"nextStep"` // null when none is left
}

type NextStepJSON struct {
	Kind string  `json:"kind"`
	Date string  `json:"date"`
	Time *string `json:"time"`
}

type OpportunityPageJSON struct {
	ID         string                     `json:"id"`
	Role       string                     `json:"role"`
	Stage      string                     `json:"stage"`
	Outcome    *string                    `json:"outcome"`
	Interest   string                     `json:"interest"`
	FitNote    string                     `json:"fitNote"`
	Details    string                     `json:"details"`
	Pay        PayJSON                    `json:"pay"`
	Conditions ConditionsJSON             `json:"conditions"`
	Perks      []string                   `json:"perks"`
	Steps      []OpportunityPageStepJSON  `json:"steps"` // by date, then time
	Recruiter  *RecruiterRefJSON          `json:"recruiter"`
	Company    OpportunityPageCompanyJSON `json:"company"`
}

type OpportunityPageStepJSON struct {
	StepJSON
	Next bool `json:"next"`
}
