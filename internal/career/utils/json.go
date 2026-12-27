// Package utils holds helpers the Career Module's layers share.
package utils

import (
	"slices"
	"strings"
	"time"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/career/model"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// OrNull is nil for "". Optional texts stay pointers in a Tool's answer: see the model's info.md.
func OrNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Trimmed trims each item and leaves out the blank ones.
func Trimmed(list []string) []string {
	out := []string{}
	for _, item := range list {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func channelOf(c model.Conversation) string {
	if c.Channel == "" {
		return model.ChannelLinkedIn
	}
	return c.Channel
}

func ToConversationJSON(c model.Conversation) model.ConversationJSON {
	j := model.ConversationJSON{
		ID:       c.ID.Hex(),
		Channel:  channelOf(c),
		ThreadID: c.ThreadID,
		Subject:  c.Subject,
		URL:      c.URL,
		Person:   model.PersonJSON{Name: c.Person.Name, ProfileURL: c.Person.ProfileURL, Email: c.Person.Email},
		Messages: []model.MessageJSON{},
		Ignored:  c.Ignored,
	}
	for _, m := range c.Messages {
		j.Messages = append(j.Messages, model.MessageJSON{
			ID: m.LinkedInID, From: m.From, SentAt: m.SentAt, Text: m.Text, GmailID: m.GmailID, Attachments: m.Attachments,
		})
	}
	if id, ok := c.RecruiterID.Get(); ok {
		j.RecruiterID = OrNull(id.Hex())
	}
	if r, ok := c.SuggestedReply.Get(); ok {
		j.SuggestedReply = &model.SuggestedReplyJSON{
			Text: r.Text, Language: r.Language, Kind: r.Kind, Answers: r.Answers,
			Notes: append([]model.LanguageNote{}, r.Notes...), WrittenAt: r.WrittenAt,
			MarkedRepliedAt: mo.EmptyableToOption(r.MarkedRepliedAt),
		}
	}
	return j
}

func ToRecruiterJSON(r model.Recruiter) model.RecruiterJSON {
	return model.RecruiterJSON{
		ID: r.ID.Hex(), Name: r.Name, ProfileURL: r.ProfileURL, Kind: r.Kind, Organisation: r.Organisation,
		Emails: append([]string{}, r.Emails...),
	}
}

func ToOpportunityJSON(o model.Opportunity, company model.Company) model.OpportunityJSON {
	j := model.OpportunityJSON{
		ID:       o.ID.Hex(),
		Company:  model.CompanyRefJSON{ID: company.ID.Hex(), Name: company.Name},
		Role:     o.Role,
		Stage:    o.Stage,
		Outcome:  OrNull(o.Outcome),
		Interest: o.Interest,
	}
	if id, ok := o.RecruiterID.Get(); ok {
		j.RecruiterID = OrNull(id.Hex())
	}
	return j
}

func ToPayJSON(pay model.Pay) model.PayJSON {
	return model.PayJSON{FirstStated: pay.FirstStated, Offered: pay.Offered, BonusIncluded: pay.BonusIncluded}
}

func ToConditionsJSON(c model.Conditions) model.ConditionsJSON {
	return model.ConditionsJSON{
		Remote:          OrNull(c.Remote),
		OfficeDays:      c.OfficeDays,
		OfficeLocation:  c.OfficeLocation,
		WorkingLanguage: OrNull(c.WorkingLanguage),
	}
}

func ToStepJSON(step model.Step) model.StepJSON {
	return model.StepJSON{ID: step.ID.Hex(), Kind: step.Kind, Date: step.Date, Time: OrNull(step.Time), Notes: step.Notes}
}

func ToTopOpportunityJSON(o model.Opportunity, company model.Company, today coremodel.Day) model.TopOpportunityJSON {
	j := model.TopOpportunityJSON{
		ID:       o.ID.Hex(),
		Company:  model.CompanyRefJSON{ID: company.ID.Hex(), Name: company.Name},
		Role:     o.Role,
		Stage:    o.Stage,
		Interest: o.Interest,
	}
	if step, ok := NextStep(o, today).Get(); ok {
		j.NextStep = &model.NextStepJSON{Kind: step.Kind, Date: step.Date, Time: OrNull(step.Time)}
	}
	return j
}

// ToOpportunityPageJSON marks the next Step from today.
func ToOpportunityPageJSON(o model.Opportunity, company model.Company, recruiter mo.Option[model.Recruiter], today coremodel.Day) model.OpportunityPageJSON {
	j := model.OpportunityPageJSON{
		ID:         o.ID.Hex(),
		Role:       o.Role,
		Stage:      o.Stage,
		Outcome:    OrNull(o.Outcome),
		Interest:   o.Interest,
		FitNote:    o.FitNote,
		Details:    o.Details,
		Pay:        ToPayJSON(o.Pay),
		Conditions: ToConditionsJSON(o.Conditions),
		Perks:      append([]string{}, o.Perks...),
		Steps:      []model.OpportunityPageStepJSON{},
		Company: model.OpportunityPageCompanyJSON{
			ID: company.ID.Hex(), Name: company.Name, LinkedInURL: company.LinkedInURL, WebsiteURL: company.WebsiteURL, Brief: company.Brief,
		},
	}
	next := NextStep(o, today)
	for _, step := range o.Steps {
		j.Steps = append(j.Steps, model.OpportunityPageStepJSON{StepJSON: ToStepJSON(step), Next: next.IsPresent() && step.ID == next.MustGet().ID})
	}
	if recruiter, ok := recruiter.Get(); ok {
		j.Recruiter = &model.RecruiterRefJSON{ID: recruiter.ID.Hex(), Name: recruiter.Name}
	}
	return j
}

// ToRecruiterPageConversationJSON keeps c's last n messages by when they were sent, oldest first.
func ToRecruiterPageConversationJSON(c model.Conversation, n int) model.RecruiterPageConversationJSON {
	messages := slices.Clone(c.Messages)
	slices.SortStableFunc(messages, func(a, b model.Message) int { return a.SentAt.Compare(b.SentAt) })
	if len(messages) > n {
		messages = messages[len(messages)-n:]
	}
	j := model.RecruiterPageConversationJSON{ID: c.ID.Hex(), Channel: channelOf(c), Subject: c.Subject, URL: c.URL, Messages: []model.MessageJSON{}}
	for _, m := range messages {
		// A Gmail message has no LinkedIn id: the page keys it by Gmail's.
		id := m.LinkedInID
		if id == "" {
			id = m.GmailID
		}
		j.Messages = append(j.Messages, model.MessageJSON{
			ID: id, From: m.From, SentAt: m.SentAt, Text: m.Text, GmailID: m.GmailID, Attachments: m.Attachments,
		})
	}
	if r, ok := c.SuggestedReply.Get(); ok {
		j.SuggestedReply = &model.RecruiterPageReplyJSON{
			Text: r.Text, Language: r.Language, Kind: r.Kind, Notes: append([]model.LanguageNote{}, r.Notes...),
			MarkedRepliedAt: mo.EmptyableToOption(r.MarkedRepliedAt),
		}
	}
	return j
}

// ToRecruiterReplyJSON is for a c with a Suggested Reply.
func ToRecruiterReplyJSON(recruiter model.Recruiter, c model.Conversation) model.RecruiterReplyJSON {
	firstLine, _, _ := strings.Cut(c.SuggestedReply.OrEmpty().Text, "\n")
	return model.RecruiterReplyJSON{
		ID: recruiter.ID.Hex(), Name: recruiter.Name, Organisation: recruiter.Organisation,
		LastMessageAt: lastFromRecruiter(c), FirstLine: strings.TrimSpace(firstLine),
	}
}

// lastFromRecruiter falls back to c's newest message if the Recruiter sent none.
func lastFromRecruiter(c model.Conversation) time.Time {
	var last time.Time
	for _, m := range c.Messages {
		if m.From == model.MessageFromOther && m.SentAt.After(last) {
			last = m.SentAt
		}
	}
	if last.IsZero() {
		return c.Newest
	}
	return last
}
