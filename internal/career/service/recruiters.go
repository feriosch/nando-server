package service

import (
	"net/http"
	"slices"
	"strings"

	"github.com/feriosch/nando-server/internal/career/model"
	careerutils "github.com/feriosch/nando-server/internal/career/utils"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

const pageMessages = 5

// RecruitersService serves the app's Recruiter page.
type RecruitersService struct {
	recruiters    model.RecruitersRepository
	conversations model.ConversationsRepository
}

func NewRecruiters(recruiters model.RecruitersRepository, conversations model.ConversationsRepository) *RecruitersService {
	return &RecruitersService{recruiters: recruiters, conversations: conversations}
}

func (s *RecruitersService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/career/recruiters/{id}", s.getPage)
}

// getPage lists the Recruiter's Conversations newest first.
func (s *RecruitersService) getPage(w http.ResponseWriter, r *http.Request) {
	recruiter, ok := careerutils.FromPath(w, r, "Recruiter", s.recruiters.GetByID)
	if !ok {
		return
	}
	conversations, err := s.conversations.ByRecruiter(r.Context(), recruiter.ID).Get()
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	slices.SortFunc(conversations, func(a, b model.Conversation) int {
		if c := b.Newest.Compare(a.Newest); c != 0 {
			return c
		}
		return strings.Compare(a.ID.Hex(), b.ID.Hex())
	})
	page := model.RecruiterPageJSON{RecruiterJSON: careerutils.ToRecruiterJSON(recruiter), Conversations: []model.RecruiterPageConversationJSON{}}
	for _, c := range conversations {
		page.Conversations = append(page.Conversations, careerutils.ToRecruiterPageConversationJSON(c, pageMessages))
	}
	coreutils.WriteJSON(w, http.StatusOK, page)
}
