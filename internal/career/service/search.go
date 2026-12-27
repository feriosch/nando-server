package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/feriosch/nando-server/internal/career/model"
	careerutils "github.com/feriosch/nando-server/internal/career/utils"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// SearchService serves career_search, for the Owner's chat skills.
type SearchService struct {
	recruiters           model.RecruitersRepository
	conversations        model.ConversationsRepository
	companies            model.CompaniesRepository
	opportunities        model.OpportunitiesRepository
	opportunitiesService *OpportunitiesService
}

func NewSearch(recruiters model.RecruitersRepository, conversations model.ConversationsRepository, companies model.CompaniesRepository,
	opportunities model.OpportunitiesRepository, opportunitiesService *OpportunitiesService) *SearchService {
	return &SearchService{recruiters: recruiters, conversations: conversations, companies: companies, opportunities: opportunities,
		opportunitiesService: opportunitiesService}
}

func (s *SearchService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "career_search",
		Description: "Finds Recruiters (by name or their agency or Company), Companies (by name) and Opportunities " +
			"(by role, or by their Company's name), open or closed, ignoring case, Recruiters by their LinkedIn profileUrl, matched exactly, case included, and Recruiters by an email address they are known by, ignoring case. A Recruiter comes with their Conversations, " +
			"each with whether it has a Suggested Reply (career_get_conversation reads one), and the Opportunities they brought, " +
			"in short (none for a Lead; career_get_opportunity reads one). " +
			"Answers {\"recruiters\": [{\"id\", \"name\", \"profileUrl\", \"kind\", \"organisation\", " +
			"\"conversations\": [{\"id\", \"hasSuggestedReply\"}], \"opportunities\": [{\"id\", \"company\", \"role\", \"recruiterId\", \"stage\", \"outcome\", \"interest\"}]}], \"companies\": [{\"id\", \"name\"}], " +
			"\"opportunities\": [{\"id\", \"company\", \"role\", \"recruiterId\", \"stage\", \"outcome\", \"interest\"}]}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.searchTool(ctx, arguments).Get()
		},
	}}
}

func (s *SearchService) searchTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		return mo.Err[any](errors.New("query can't be empty"))
	}
	found := model.SearchJSON{Recruiters: []model.FoundRecruiterJSON{}, Companies: []model.CompanyRefJSON{}, Opportunities: []model.OpportunityJSON{}}
	recruiters, err := s.recruiters.Search(ctx, query).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	for _, r := range recruiters {
		filed, err := s.conversations.ByRecruiter(ctx, r.ID).Get()
		if err != nil {
			return mo.Err[any](err)
		}
		j := model.FoundRecruiterJSON{RecruiterJSON: careerutils.ToRecruiterJSON(r), Conversations: []model.FoundConversationJSON{}}
		for _, c := range filed {
			j.Conversations = append(j.Conversations, model.FoundConversationJSON{ID: c.ID.Hex(), HasSuggestedReply: c.SuggestedReply.IsPresent()})
		}
		if j.Opportunities, err = s.opportunitiesService.ByRecruiter(ctx, r.ID).Get(); err != nil {
			return mo.Err[any](err)
		}
		found.Recruiters = append(found.Recruiters, j)
	}
	companies, err := s.companies.Search(ctx, query).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	companyIDs := []bson.ObjectID{}
	for _, c := range companies {
		found.Companies = append(found.Companies, model.CompanyRefJSON{ID: c.ID.Hex(), Name: c.Name})
		companyIDs = append(companyIDs, c.ID)
	}
	opportunities, err := s.opportunities.Search(ctx, query, companyIDs).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	if found.Opportunities, err = s.opportunitiesService.shortAll(ctx, opportunities).Get(); err != nil {
		return mo.Err[any](err)
	}
	return mo.Ok[any](found)
}
