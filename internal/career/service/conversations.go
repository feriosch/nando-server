package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/feriosch/nando-server/internal/career/model"
	careerutils "github.com/feriosch/nando-server/internal/career/utils"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

// ConversationsService sorts Conversations, and serves the app's mark that the Owner replied.
type ConversationsService struct {
	scheduledTask *coreutils.ScheduledTask
	conversations model.ConversationsRepository
	recruiters    model.RecruitersRepository
	work          model.WorkRepository
	now           func() time.Time
}

func NewConversations(scheduledTask *coreutils.ScheduledTask, conversations model.ConversationsRepository, recruiters model.RecruitersRepository,
	work model.WorkRepository, now func() time.Time) *ConversationsService {
	return &ConversationsService{scheduledTask: scheduledTask, conversations: conversations, recruiters: recruiters, work: work, now: now}
}

// complete does the Conversation's open Items of kinds, as a run's work.
func (s *ConversationsService) complete(ctx context.Context, id bson.ObjectID, kinds ...string) error {
	if err := s.work.Complete(ctx, id, kinds, s.now()).Error(); err != nil {
		return err
	}
	s.scheduledTask.RunWorking(ctx)
	return nil
}

func (s *ConversationsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/career/conversations/{id}/replied", s.markReplied)
	mux.HandleFunc("DELETE /api/career/conversations/{id}/replied", s.unmarkReplied)
}

// unmarkReplied is Undo. A follow_up Item the tick queued for the mark is done with it.
func (s *ConversationsService) unmarkReplied(w http.ResponseWriter, r *http.Request) {
	conversation, ok := careerutils.FromPath(w, r, "Conversation", s.conversations.GetByID)
	if !ok {
		return
	}
	if reply, ok := conversation.SuggestedReply.Get(); ok && !reply.MarkedRepliedAt.IsZero() {
		if err := s.conversations.UnmarkReplied(r.Context(), conversation.ID).Error(); err != nil {
			coreutils.ServerError(w, err)
			return
		}
		// Not s.complete: no run did it, so the run's activity is unchanged.
		if err := s.work.Complete(r.Context(), conversation.ID, []string{model.ItemFollowUp}, s.now()).Error(); err != nil {
			coreutils.ServerError(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *ConversationsService) markReplied(w http.ResponseWriter, r *http.Request) {
	conversation, ok := careerutils.FromPath(w, r, "Conversation", s.conversations.GetByID)
	if !ok {
		return
	}
	reply, ok := conversation.SuggestedReply.Get()
	if !ok {
		http.Error(w, "that Conversation has no Suggested Reply", http.StatusConflict)
		return
	}
	if err := s.conversations.MarkReplied(r.Context(), conversation.ID, reply, s.now()).Error(); err != nil {
		coreutils.ServerError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *ConversationsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "career_ignore_thread",
		Description: "Marks a Conversation as a thread that isn't about a role, such as a friend's message or a sales pitch. " +
			"Its messages, person, URL and subject are deleted and only its thread ID stays, LinkedIn's or Gmail's, so later LinkedIn Syncs and Gmail Career Syncs drop its messages. " +
			"It does the Conversation's sort Item. Answers the Conversation as it now is.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"conversationId":{"type":"string"}},` +
			`"required":["conversationId"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.ignoreTool(ctx, arguments).Get()
		},
	}, {
		Name: "career_file_conversation",
		Description: "Files a Conversation about roles under its Recruiter: an existing one (recruiterId), " +
			"or a new one (recruiter: name, LinkedIn profileUrl, kind agency or in_house, and organisation, their agency or Company). " +
			"Look for an existing Recruiter first, with career_search or the Recruiter on the run's Items. " +
			"A Recruiter with no profileUrl takes the Conversation's person.profileUrl, if it has one; one they have is kept. " +
			"It does the Conversation's sort Item. Answers {\"conversation\", \"recruiter\"}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"conversationId":{"type":"string"},` +
			`"recruiterId":{"type":"string","description":"An existing Recruiter."},` +
			`"recruiter":{"type":"object","description":"A new Recruiter, when there is no recruiterId.","properties":{` +
			`"name":{"type":"string"},` +
			`"profileUrl":{"type":"string"},` +
			`"kind":{"type":"string","enum":["agency","in_house"]},` +
			`"organisation":{"type":"string"}},` +
			`"required":["name","kind"]}},` +
			`"required":["conversationId"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.fileTool(ctx, arguments).Get()
		},
	}, {
		Name: "career_add_gmail_thread",
		Description: "Adds a Gmail thread the Owner labeled Career to Nando, in a Gmail Career Sync (ADR 0010): it becomes a Gmail Conversation " +
			"the first time, and later only its messages Nando doesn't hold are stored. Give each message's gmailId, from (owner for the Owner's " +
			"own mail, else other), sentAt, its own new text only (no quoted thread or long signature) and its attachments' names. " +
			"person is the thread's other side: name and email. A thread already ignored stores nothing. A message from the Owner newer than the " +
			"message the Suggested Reply answers removes it, as on LinkedIn. Answers {\"conversation\", \"stored\", \"recruiter\"}: " +
			"recruiter is the one it is filed under, or null.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"threadId":{"type":"string","description":"Gmail's thread id."},` +
			`"url":{"type":"string","description":"The thread in Gmail."},` +
			`"subject":{"type":"string"},` +
			`"person":{"type":"object","properties":{"name":{"type":"string"},"email":{"type":"string"}},"required":["email"]},` +
			`"messages":{"type":"array","items":{"type":"object","properties":{` +
			`"gmailId":{"type":"string"},` +
			`"from":{"type":"string","enum":["owner","other"]},` +
			`"sentAt":{"type":"string","format":"date-time"},` +
			`"text":{"type":"string"},` +
			`"attachments":{"type":"array","items":{"type":"string"}}},` +
			`"required":["gmailId","from","sentAt","text"]}}},` +
			`"required":["threadId","person","messages"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.addGmailThreadTool(ctx, arguments).Get()
		},
	}, {
		Name: "career_remove_recruiter_email",
		Description: "Forgets an email address a Recruiter was remembered by, when it isn't theirs, such as an agency's shared inbox: " +
			"later Gmail threads from it are no longer filed to them. Conversations already filed stay filed. Answers the Recruiter.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"recruiterId":{"type":"string"},` +
			`"email":{"type":"string"}},` +
			`"required":["recruiterId","email"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.removeRecruiterEmailTool(ctx, arguments).Get()
		},
	}, {
		Name: "career_get_conversation",
		Description: "A Conversation, with its messages, the Recruiter it is filed under (recruiterId) and its current Suggested Reply. " +
			"A Suggested Reply's markedRepliedAt is when the Owner marked it replied: they already sent it in LinkedIn, and no Sync has brought it yet. " +
			"Answers the Conversation.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.getTool(ctx, arguments).Get()
		},
	}, {
		Name: "career_set_suggested_reply",
		Description: "Sets a Conversation's Suggested Reply, Claude's draft of the Owner's next message, replacing any earlier one. " +
			"Only the Owner ever sends it. language is ja or en, the language the Recruiter wrote in. " +
			"kind is answer (to the Recruiter's last message), follow_up (after 14 days of silence following the Owner's message) " +
			"or late (to a Recruiter's message more than 30 days old). answers is the sentAt of the message it answers, as the Conversation shows it; " +
			"a follow_up may instead answer the current Suggested Reply's markedRepliedAt, which stands for the Owner's message until a Sync brings it. " +
			"notes are up to 3 real mistakes in the Owner's last message: what they wrote, what is natural, and why. " +
			"It is removed once a Sync brings a newer message from the Owner. It does the Conversation's reply, late_reply or follow_up Item. " +
			"Answers the Conversation.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"conversationId":{"type":"string"},` +
			`"text":{"type":"string"},` +
			`"language":{"type":"string","enum":["ja","en"]},` +
			`"kind":{"type":"string","enum":["answer","follow_up","late"]},` +
			`"answers":{"type":"string","format":"date-time","description":"The sentAt of the message it answers."},` +
			`"notes":{"type":"array","maxItems":3,"items":{"type":"object","properties":{` +
			`"wrote":{"type":"string"},"natural":{"type":"string"},"why":{"type":"string"}},` +
			`"required":["wrote","natural","why"]}}},` +
			`"required":["conversationId","text","language","kind","answers"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.setSuggestedReplyTool(ctx, arguments).Get()
		},
	}}
}

func (s *ConversationsService) setSuggestedReplyTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ConversationID string               `json:"conversationId"`
		Text           string               `json:"text"`
		Language       string               `json:"language"`
		Kind           string               `json:"kind"`
		Answers        time.Time            `json:"answers"`
		Notes          []model.LanguageNote `json:"notes"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	id, err := careerutils.ID("Conversation", args.ConversationID).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	held, err := s.conversations.GetByID(ctx, id).Get()
	if err != nil {
		return mo.Err[any](careerutils.Found(err, "Conversation", args.ConversationID))
	}
	reply := model.SuggestedReply{
		Text: strings.TrimSpace(args.Text), Language: args.Language, Kind: args.Kind, Answers: args.Answers,
		Notes: []model.LanguageNote{}, WrittenAt: s.now(),
	}
	switch {
	case reply.Text == "":
		return mo.Err[any](errors.New("a Suggested Reply needs its text"))
	case reply.Language != model.LanguageJA && reply.Language != model.LanguageEN:
		return mo.Err[any](errors.New("a Suggested Reply's language is ja or en"))
	case !slices.Contains([]string{model.ReplyAnswer, model.ReplyFollowUp, model.ReplyLate}, reply.Kind):
		return mo.Err[any](errors.New("a Suggested Reply's kind is answer, follow_up or late"))
	case !slices.ContainsFunc(held.Messages, func(m model.Message) bool { return sameTime(m.SentAt, args.Answers) }) &&
		!(reply.Kind == model.ReplyFollowUp && followsUpMark(held, args.Answers)):
		return mo.Err[any](errors.New("answers is the sentAt of a message in the Conversation, or for a follow_up the markedRepliedAt of its Suggested Reply, " +
			"as career_get_conversation shows them"))
	case reply.Kind != model.ReplyFollowUp && !sameTime(args.Answers, newestFrom(held, model.MessageFromOther)):
		return mo.Err[any](fmt.Errorf("an answer or late reply answers the Recruiter's newest message, sent at %s: read the Conversation again with career_get_conversation",
			newestFrom(held, model.MessageFromOther).Format(time.RFC3339)))
	case len(args.Notes) > model.MaxLanguageNotes:
		return mo.Err[any](fmt.Errorf("a Suggested Reply has at most %d language notes", model.MaxLanguageNotes))
	}
	// For the Notification of the Sync that brought the message it answers.
	for _, m := range held.Messages {
		if sameTime(m.SentAt, args.Answers) && m.From == model.MessageFromOther {
			reply.SyncID = m.SyncID
		}
	}
	for _, n := range args.Notes {
		n = model.LanguageNote{Wrote: strings.TrimSpace(n.Wrote), Natural: strings.TrimSpace(n.Natural), Why: strings.TrimSpace(n.Why)}
		if n.Wrote == "" || n.Natural == "" || n.Why == "" {
			return mo.Err[any](errors.New("each language note needs what the Owner wrote, what is natural, and why"))
		}
		reply.Notes = append(reply.Notes, n)
	}
	conversation, err := s.conversations.SetSuggestedReply(ctx, id, reply).Get()
	if err != nil {
		if errors.Is(err, coreutils.ErrNotFound) {
			return mo.Err[any](errors.New("that Conversation is ignored: it isn't about a role"))
		}
		return mo.Err[any](err)
	}
	if err := s.complete(ctx, id, model.ItemReply, model.ItemLateReply, model.ItemFollowUp); err != nil {
		return mo.Err[any](err)
	}
	return mo.Ok[any](careerutils.ToConversationJSON(conversation))
}

// followsUpMark: a follow-up may answer the mark, which stands for the Owner's message until a Sync brings it.
func followsUpMark(c model.Conversation, answers time.Time) bool {
	reply, ok := c.SuggestedReply.Get()
	return ok && !reply.MarkedRepliedAt.IsZero() && sameTime(reply.MarkedRepliedAt, answers)
}

func newestFrom(c model.Conversation, sender string) time.Time {
	var newest time.Time
	for _, m := range c.Messages {
		if m.From == sender && m.SentAt.After(newest) {
			newest = m.SentAt
		}
	}
	return newest
}

func (s *ConversationsService) recruiter(ctx context.Context, hex string) mo.Result[model.Recruiter] {
	id, err := careerutils.ID("Recruiter", hex).Get()
	if err != nil {
		return mo.Err[model.Recruiter](err)
	}
	recruiter, err := s.recruiters.GetByID(ctx, id).Get()
	if err != nil {
		return mo.Err[model.Recruiter](careerutils.Found(err, "Recruiter", hex))
	}
	return mo.Ok(recruiter)
}

// sameTime is to the millisecond, as MongoDB keeps times.
func sameTime(a, b time.Time) bool {
	return a.Truncate(time.Millisecond).Equal(b.Truncate(time.Millisecond))
}

func (s *ConversationsService) getTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	id, err := careerutils.ID("Conversation", args.ID).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	conversation, err := s.conversations.GetByID(ctx, id).Get()
	if err != nil {
		return mo.Err[any](careerutils.Found(err, "Conversation", args.ID))
	}
	return mo.Ok[any](careerutils.ToConversationJSON(conversation))
}

func (s *ConversationsService) fileTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ConversationID string               `json:"conversationId"`
		RecruiterID    string               `json:"recruiterId"`
		Recruiter      *model.RecruiterJSON `json:"recruiter"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	id, err := careerutils.ID("Conversation", args.ConversationID).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	// Check everything before storing a new Recruiter.
	held, err := s.conversations.GetByID(ctx, id).Get()
	if err != nil {
		return mo.Err[any](careerutils.Found(err, "Conversation", args.ConversationID))
	}
	if held.Ignored {
		return mo.Err[any](errors.New("that Conversation is ignored: it isn't about a role"))
	}
	var recruiter model.Recruiter
	switch {
	case args.RecruiterID != "":
		if recruiter, err = s.recruiter(ctx, args.RecruiterID).Get(); err != nil {
			return mo.Err[any](err)
		}
	case args.Recruiter != nil:
		r := model.Recruiter{
			Name:         strings.TrimSpace(args.Recruiter.Name),
			ProfileURL:   strings.TrimSpace(args.Recruiter.ProfileURL),
			Kind:         args.Recruiter.Kind,
			Organisation: strings.TrimSpace(args.Recruiter.Organisation),
		}
		if r.ProfileURL == "" {
			r.ProfileURL = held.Person.ProfileURL
		}
		if r.Name == "" {
			return mo.Err[any](errors.New("a new Recruiter needs a name"))
		}
		if r.Kind != model.RecruiterAgency && r.Kind != model.RecruiterInHouse {
			return mo.Err[any](fmt.Errorf("a Recruiter's kind is %s or %s", model.RecruiterAgency, model.RecruiterInHouse))
		}
		if recruiter, err = s.recruiters.Insert(ctx, r).Get(); err != nil {
			return mo.Err[any](err)
		}
	default:
		return mo.Err[any](errors.New("file it under a Recruiter: recruiterId for an existing one, or recruiter for a new one"))
	}
	conversation, err := s.conversations.File(ctx, id, recruiter.ID).Get()
	if err != nil {
		return mo.Err[any](careerutils.Found(err, "Conversation", args.ConversationID))
	}
	// Once it's filed: a Recruiter with no link takes the Conversation's.
	if link := conversation.Person.ProfileURL; link != "" && recruiter.ProfileURL == "" {
		if err := s.recruiters.GiveProfileURL(ctx, recruiter.ID, link).Error(); err != nil {
			return mo.Err[any](err)
		}
		recruiter.ProfileURL = link
	}
	// So the next Gmail thread from the address is filed to them (ADR 0010).
	if email := conversation.Person.Email; email != "" && !slices.Contains(recruiter.Emails, email) {
		if err := s.recruiters.AddEmail(ctx, recruiter.ID, email).Error(); err != nil {
			return mo.Err[any](err)
		}
		recruiter.Emails = append(recruiter.Emails, email)
	}
	if err := s.complete(ctx, id, model.ItemSort); err != nil {
		return mo.Err[any](err)
	}
	return mo.Ok[any](model.FiledJSON{Conversation: careerutils.ToConversationJSON(conversation), Recruiter: careerutils.ToRecruiterJSON(recruiter)})
}

func (s *ConversationsService) ignoreTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ConversationID string `json:"conversationId"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	id, err := careerutils.ID("Conversation", args.ConversationID).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	conversation, err := s.conversations.Ignore(ctx, id).Get()
	if err != nil {
		return mo.Err[any](careerutils.Found(err, "Conversation", args.ConversationID))
	}
	if err := s.complete(ctx, id, model.ItemKinds...); err != nil {
		return mo.Err[any](err)
	}
	return mo.Ok[any](careerutils.ToConversationJSON(conversation))
}

type addedGmailJSON struct {
	Conversation model.ConversationJSON `json:"conversation"`
	Stored       int                    `json:"stored"`
	Recruiter    *model.RecruiterJSON   `json:"recruiter"`
}

func (s *ConversationsService) addGmailThreadTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ThreadID string              `json:"threadId"`
		URL      string              `json:"url"`
		Subject  string              `json:"subject"`
		Person   model.PersonJSON    `json:"person"`
		Messages []model.MessageJSON `json:"messages"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	update := model.ThreadUpdate{
		Channel:  model.ChannelGmail,
		ThreadID: strings.TrimSpace(args.ThreadID),
		URL:      strings.TrimSpace(args.URL),
		Subject:  strings.TrimSpace(args.Subject),
		Person:   model.Person{Name: strings.TrimSpace(args.Person.Name), Email: strings.ToLower(strings.TrimSpace(args.Person.Email))},
	}
	if update.ThreadID == "" || update.Person.Email == "" {
		return mo.Err[any](errors.New("a Gmail thread needs its threadId and its person's email"))
	}
	for _, m := range args.Messages {
		if m.GmailID == "" || m.SentAt.IsZero() || (m.From != model.MessageFromOwner && m.From != model.MessageFromOther) {
			return mo.Err[any](errors.New("every message needs its gmailId and sentAt, and from is owner or other"))
		}
		update.Messages = append(update.Messages, model.Message{
			GmailID: m.GmailID, From: m.From, SentAt: m.SentAt, Text: m.Text, Attachments: careerutils.Trimmed(m.Attachments),
		})
	}
	added, err := s.conversations.AddMessages(ctx, update).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	if added.RecruiterID.IsAbsent() && !added.Ignored {
		// A thread from an address a Recruiter writes from is theirs.
		known, err := s.recruiters.ByEmail(ctx, update.Person.Email).Get()
		switch {
		case err == nil:
			if err := s.conversations.File(ctx, added.ConversationID, known.ID).Error(); err != nil {
				return mo.Err[any](err)
			}
			added.RecruiterID = mo.Some(known.ID)
		case !errors.Is(err, coreutils.ErrNotFound):
			return mo.Err[any](err)
		}
	}
	conversation, err := s.conversations.GetByID(ctx, added.ConversationID).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	answer := addedGmailJSON{Conversation: careerutils.ToConversationJSON(conversation), Stored: added.Stored}
	if id, ok := added.RecruiterID.Get(); ok {
		recruiter, err := s.recruiters.GetByID(ctx, id).Get()
		if err != nil {
			return mo.Err[any](err)
		}
		j := careerutils.ToRecruiterJSON(recruiter)
		answer.Recruiter = &j
	}
	return mo.Ok[any](answer)
}

func (s *ConversationsService) removeRecruiterEmailTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		RecruiterID string `json:"recruiterId"`
		Email       string `json:"email"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	id, err := careerutils.ID("Recruiter", args.RecruiterID).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	recruiter, err := s.recruiters.RemoveEmail(ctx, id, strings.ToLower(strings.TrimSpace(args.Email))).Get()
	if err != nil {
		return mo.Err[any](careerutils.Found(err, "Recruiter", args.RecruiterID))
	}
	return mo.Ok[any](careerutils.ToRecruiterJSON(recruiter))
}
