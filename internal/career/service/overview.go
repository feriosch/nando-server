package service

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/feriosch/nando-server/internal/career/model"
	careerutils "github.com/feriosch/nando-server/internal/career/utils"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

// How many top Opportunities the Home Card and the Career screen show.
const (
	homeCardTop = 3
	screenTop   = 5
)

// OverviewService answers the Home Card, the Career screen and Late Replies.
type OverviewService struct {
	conversations model.ConversationsRepository
	recruiters    model.RecruitersRepository
	opportunities *OpportunitiesService
	settings      *SettingsService
}

func NewOverview(conversations model.ConversationsRepository, recruiters model.RecruitersRepository, opportunities *OpportunitiesService, settings *SettingsService) *OverviewService {
	return &OverviewService{conversations: conversations, recruiters: recruiters, opportunities: opportunities, settings: settings}
}

func (s *OverviewService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/career/home-card", s.getHomeCard)
	mux.HandleFunc("GET /api/career", s.getScreen)
	mux.HandleFunc("GET /api/career/late-replies", s.listLate)
}

func (s *OverviewService) getHomeCard(w http.ResponseWriter, r *http.Request) {
	settings, err := s.settings.Settings(r.Context()).Get()
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	waiting, err := s.waiting(r.Context()).Get()
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	ranked, err := s.opportunities.Ranked(r.Context()).Get()
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, model.HomeCardJSON{Looking: settings.Looking, Waiting: len(waiting), Top: ranked[:min(len(ranked), homeCardTop)]})
}

func (s *OverviewService) getScreen(w http.ResponseWriter, r *http.Request) {
	waiting, err := s.waiting(r.Context()).Get()
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	late, err := s.late(r.Context()).Get()
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	ranked, err := s.opportunities.Ranked(r.Context()).Get()
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, model.CareerScreenJSON{
		Waiting:     waiting,
		Top:         ranked[:min(len(ranked), screenTop)],
		Open:        len(ranked),
		LateReplies: len(late),
	})
}

func (s *OverviewService) listLate(w http.ResponseWriter, r *http.Request) {
	late, err := s.late(r.Context()).Get()
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, late)
}

// waiting is by each Recruiter's newest message waiting for an answer or a follow-up, newest first.
func (s *OverviewService) waiting(ctx context.Context) mo.Result[[]model.RecruiterReplyJSON] {
	return s.withReplies(ctx, func(a, b model.RecruiterReplyJSON) int { return b.LastMessageAt.Compare(a.LastMessageAt) },
		model.WaitingReplyKinds...)
}

// late is by each Recruiter's oldest message waiting for a Late Reply, oldest first.
func (s *OverviewService) late(ctx context.Context) mo.Result[[]model.RecruiterReplyJSON] {
	return s.withReplies(ctx, func(a, b model.RecruiterReplyJSON) int { return a.LastMessageAt.Compare(b.LastMessageAt) },
		model.ReplyLate)
}

// withReplies lists each Recruiter once, from whichever of their Conversations comes first in order. Ties fall back
// to the Recruiter's id, then the reply, so the list is the same on every request.
func (s *OverviewService) withReplies(ctx context.Context, order func(a, b model.RecruiterReplyJSON) int, kinds ...string) mo.Result[[]model.RecruiterReplyJSON] {
	conversations, err := s.conversations.WithSuggestedReply(ctx, kinds).Get()
	if err != nil {
		return mo.Err[[]model.RecruiterReplyJSON](err)
	}
	recruiters := map[bson.ObjectID]model.Recruiter{}
	listed := []model.RecruiterReplyJSON{}
	for _, c := range conversations {
		recruiter, ok := recruiters[c.RecruiterID.MustGet()]
		if !ok {
			if recruiter, err = s.recruiters.GetByID(ctx, c.RecruiterID.MustGet()).Get(); err != nil {
				return mo.Err[[]model.RecruiterReplyJSON](err)
			}
			recruiters[recruiter.ID] = recruiter
		}
		listed = append(listed, careerutils.ToRecruiterReplyJSON(recruiter, c))
	}
	slices.SortFunc(listed, func(a, b model.RecruiterReplyJSON) int {
		if c := order(a, b); c != 0 {
			return c
		}
		if c := strings.Compare(a.ID, b.ID); c != 0 {
			return c
		}
		return strings.Compare(a.FirstLine, b.FirstLine)
	})
	once, seen := []model.RecruiterReplyJSON{}, map[string]bool{}
	for _, j := range listed {
		if !seen[j.ID] {
			seen[j.ID] = true
			once = append(once, j)
		}
	}
	return mo.Ok(once)
}
