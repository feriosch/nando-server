package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/career/model"
	careerutils "github.com/feriosch/nando-server/internal/career/utils"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

type CompaniesService struct {
	companies            model.CompaniesRepository
	opportunities        model.OpportunitiesRepository
	opportunitiesService *OpportunitiesService
}

func NewCompanies(companies model.CompaniesRepository, opportunities model.OpportunitiesRepository, opportunitiesService *OpportunitiesService) *CompaniesService {
	return &CompaniesService{companies: companies, opportunities: opportunities, opportunitiesService: opportunitiesService}
}

func (s *CompaniesService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "career_save_company",
		Description: "Creates a Company, or, with id, updates one: only the fields sent change. " +
			"brief is the Company Brief, a summary from public information only (what they do, size, tech, reputation, red flags), " +
			"stopping where only the Owner could add more; notes are anything else worth keeping. " +
			"A new Company needs a name no Company has. Answers the Company with its Opportunities.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"id":{"type":"string","description":"The Company to update; leave out to create one."},` +
			`"name":{"type":"string"},` +
			`"linkedInUrl":{"type":"string"},` +
			`"websiteUrl":{"type":"string"},` +
			`"brief":{"type":"string"},` +
			`"notes":{"type":"string"}}}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.saveCompanyTool(ctx, arguments).Get()
		},
	}, {
		Name:        "career_get_company",
		Description: "A Company, with its Company Brief, notes and Opportunities. Answers the Company.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.getCompanyTool(ctx, arguments).Get()
		},
	}}
}

func (s *CompaniesService) saveCompanyTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID          string  `json:"id"`
		Name        *string `json:"name"`
		LinkedInURL *string `json:"linkedInUrl"`
		WebsiteURL  *string `json:"websiteUrl"`
		Brief       *string `json:"brief"`
		Notes       *string `json:"notes"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	var company model.Company
	if args.ID != "" {
		found, err := s.company(ctx, args.ID).Get()
		if err != nil {
			return mo.Err[any](err)
		}
		company = found
	} else if args.Name == nil {
		return mo.Err[any](errors.New("a new Company needs its name"))
	}
	if args.Name != nil {
		name := strings.TrimSpace(*args.Name)
		if name == "" {
			return mo.Err[any](errors.New("a Company's name can't be empty"))
		}
		other, err := s.companies.GetByName(ctx, name).Get()
		if err == nil && other.ID != company.ID {
			return mo.Err[any](fmt.Errorf("the Company %s (%s) already has that name", other.ID.Hex(), other.Name))
		}
		if err != nil && !errors.Is(err, coreutils.ErrNotFound) {
			return mo.Err[any](err)
		}
		company.Name = name
	}
	for field, value := range map[*string]*string{
		&company.LinkedInURL: args.LinkedInURL, &company.WebsiteURL: args.WebsiteURL,
		&company.Brief: args.Brief, &company.Notes: args.Notes,
	} {
		if value != nil {
			*field = strings.TrimSpace(*value)
		}
	}
	if args.ID == "" {
		inserted, err := s.companies.Insert(ctx, company).Get()
		if err != nil {
			return mo.Err[any](err)
		}
		company = inserted
	} else if err := s.companies.Replace(ctx, company).Error(); err != nil {
		return mo.Err[any](err)
	}
	return mo.TupleToResult[any](s.companyJSON(ctx, company).Get())
}

func (s *CompaniesService) getCompanyTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args idArgs
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	company, err := s.company(ctx, args.ID).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	return mo.TupleToResult[any](s.companyJSON(ctx, company).Get())
}

func (s *CompaniesService) companyJSON(ctx context.Context, c model.Company) mo.Result[model.CompanyJSON] {
	opportunities, err := s.opportunities.ByCompany(ctx, c.ID).Get()
	if err != nil {
		return mo.Err[model.CompanyJSON](err)
	}
	short, err := s.opportunitiesService.shortAll(ctx, opportunities).Get()
	if err != nil {
		return mo.Err[model.CompanyJSON](err)
	}
	return mo.Ok(model.CompanyJSON{
		ID: c.ID.Hex(), Name: c.Name, LinkedInURL: c.LinkedInURL, WebsiteURL: c.WebsiteURL, Brief: c.Brief, Notes: c.Notes,
		Opportunities: short,
	})
}

func (s *CompaniesService) company(ctx context.Context, hex string) mo.Result[model.Company] {
	id, err := careerutils.ID("Company", hex).Get()
	if err != nil {
		return mo.Err[model.Company](err)
	}
	company, err := s.companies.GetByID(ctx, id).Get()
	if err != nil {
		return mo.Err[model.Company](careerutils.Found(err, "Company", hex))
	}
	return mo.Ok(company)
}
