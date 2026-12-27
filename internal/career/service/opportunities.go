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

type OpportunitiesService struct {
	opportunities model.OpportunitiesRepository
	companies     model.CompaniesRepository
	recruiters    model.RecruitersRepository
	core          coremodel.CoreService
}

func NewOpportunities(opportunities model.OpportunitiesRepository, companies model.CompaniesRepository, recruiters model.RecruitersRepository, core coremodel.CoreService) *OpportunitiesService {
	return &OpportunitiesService{opportunities: opportunities, companies: companies, recruiters: recruiters, core: core}
}

func (s *OpportunitiesService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/career/opportunities", s.listOpen)
	mux.HandleFunc("GET /api/career/opportunities/{id}", s.getPage)
}

func (s *OpportunitiesService) listOpen(w http.ResponseWriter, r *http.Request) {
	ranked, err := s.Ranked(r.Context()).Get()
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, ranked)
}

// Ranked is every open Opportunity, top first.
func (s *OpportunitiesService) Ranked(ctx context.Context) mo.Result[[]model.TopOpportunityJSON] {
	open, err := s.opportunities.Open(ctx).Get()
	if err != nil {
		return mo.Err[[]model.TopOpportunityJSON](err)
	}
	today, err := s.core.Today(ctx)
	if err != nil {
		return mo.Err[[]model.TopOpportunityJSON](err)
	}
	careerutils.Rank(open, today)
	ranked := []model.TopOpportunityJSON{}
	for _, o := range open {
		company, err := s.companies.GetByID(ctx, o.CompanyID).Get()
		if err != nil {
			return mo.Err[[]model.TopOpportunityJSON](err)
		}
		ranked = append(ranked, careerutils.ToTopOpportunityJSON(o, company, today))
	}
	return mo.Ok(ranked)
}

func (s *OpportunitiesService) getPage(w http.ResponseWriter, r *http.Request) {
	o, ok := careerutils.FromPath(w, r, "Opportunity", s.opportunities.GetByID)
	if !ok {
		return
	}
	company, err := s.companies.GetByID(r.Context(), o.CompanyID).Get()
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	recruiter := mo.None[model.Recruiter]()
	if id, ok := o.RecruiterID.Get(); ok {
		brought, err := s.recruiters.GetByID(r.Context(), id).Get()
		if err != nil {
			coreutils.ServerError(w, err)
			return
		}
		recruiter = mo.Some(brought)
	}
	today, err := s.core.Today(r.Context())
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, careerutils.ToOpportunityPageJSON(o, company, recruiter, today))
}

const salarySchema = `{"type":"object","description":"Annual, in JPY.","properties":{"min":{"type":"integer"},"max":{"type":"integer"}}}`

func (s *OpportunitiesService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "career_save_opportunity",
		Description: "Creates an Opportunity, one role at one Company, or, with id, updates one: only the fields sent change. " +
			"company is an existing one ({\"id\"}) or a new one by name ({\"name\"}); a name the Tools already hold is that Company. " +
			"A new Opportunity needs company and role, starts introduced with Normal Interest, and has the Recruiter who brought it, if any. " +
			"The stage skips ahead (introduced, in_process, offer, closed) but never goes back. closed needs an outcome: " +
			"accepted, declined (the Owner turned down an Offer), withdrawn (the Owner stepped away before an Offer), " +
			"rejected (the Company said no) or faded. pay and conditions replace what was there. " +
			"Answers the Opportunity.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"id":{"type":"string","description":"The Opportunity to update; leave out to create one."},` +
			`"company":{"type":"object","properties":{"id":{"type":"string"},"name":{"type":"string"}}},` +
			`"role":{"type":"string"},` +
			`"recruiterId":{"type":["string","null"],"description":"The Recruiter who brought it; null for none."},` +
			`"stage":{"type":"string","enum":["introduced","in_process","offer","closed"]},` +
			`"outcome":{"type":"string","enum":["accepted","declined","withdrawn","rejected","faded"]},` +
			`"interest":{"type":"string","enum":["high","normal","low"]},` +
			`"fitNote":{"type":"string","description":"How well it fits the Career Profile."},` +
			`"details":{"type":"string","description":"Free text, such as a job-description summary or what the Recruiter said."},` +
			`"pay":{"type":"object","properties":{` +
			`"firstStated":` + salarySchema + `,` +
			`"offered":` + salarySchema + `,` +
			`"bonusIncluded":{"type":"boolean"}}},` +
			`"conditions":{"type":"object","properties":{` +
			`"remote":{"type":"string","enum":["remote","hybrid","office"]},` +
			`"officeDays":{"type":"integer","description":"For hybrid: days a week in the office."},` +
			`"officeLocation":{"type":"string"},` +
			`"workingLanguage":{"type":"string","enum":["ja","en","mixed"]}}},` +
			`"perks":{"type":"array","items":{"type":"string"},"description":"What it offers beyond pay and conditions, such as a housing allowance."}}}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.saveTool(ctx, arguments).Get()
		},
	}, {
		Name: "career_reopen_opportunity",
		Description: "Reopens a faded Opportunity, one closed because 30 days passed with no message about it, " +
			"back to the Stage it had. No other closed Opportunity is reopened. Answers the Opportunity.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.reopenTool(ctx, arguments).Get()
		},
	}, {
		Name:        "career_get_opportunity",
		Description: "Everything about an Opportunity, open or closed, with its Steps by date. Answers the Opportunity.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.getTool(ctx, arguments).Get()
		},
	}, {
		Name: "career_delete_opportunity",
		Description: "Deletes an Opportunity and its Steps for good, for an Opportunity saved by mistake. " +
			"It can't be undone: ask the Owner first. An Opportunity that ended is closed with an outcome instead. Answers {}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.deleteTool(ctx, arguments).Get()
		},
	}, {
		Name: "career_save_step",
		Description: "Adds a Step to an Opportunity, one dated event in its process of any kind (casual interview, take-home assignment, final interview…), " +
			"or, with stepId, replaces one. date is YYYY-MM-DD and time, if known, HH:MM, in the Owner Time Zone. Answers the Opportunity.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"opportunityId":{"type":"string"},` +
			`"stepId":{"type":"string","description":"The Step to replace; leave out to add one."},` +
			`"kind":{"type":"string"},` +
			`"date":{"type":"string","format":"date"},` +
			`"time":{"type":"string","description":"HH:MM"},` +
			`"notes":{"type":"string"}},` +
			`"required":["opportunityId","kind","date"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.saveStepTool(ctx, arguments).Get()
		},
	}, {
		Name:        "career_delete_step",
		Description: "Deletes a Step from an Opportunity for good, for a Step saved by mistake. It can't be undone: ask the Owner first. Answers the Opportunity.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"opportunityId":{"type":"string"},"stepId":{"type":"string"}},"required":["opportunityId","stepId"]}`),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.deleteStepTool(ctx, arguments).Get()
		},
	}}
}

type idArgs struct {
	ID string `json:"id"`
}

func (s *OpportunitiesService) getTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args idArgs
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	o, err := s.opportunity(ctx, args.ID).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	return mo.TupleToResult[any](s.fullJSON(ctx, o).Get())
}

func (s *OpportunitiesService) deleteTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args idArgs
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	o, err := s.opportunity(ctx, args.ID).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	if err := s.opportunities.Delete(ctx, o.ID).Error(); err != nil {
		return mo.Err[any](err)
	}
	return mo.Ok[any](model.OpportunityDeletedJSON{Deleted: o.ID.Hex()})
}

func (s *OpportunitiesService) saveStepTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		OpportunityID string `json:"opportunityId"`
		StepID        string `json:"stepId"`
		Kind          string `json:"kind"`
		Date          string `json:"date"`
		Time          string `json:"time"`
		Notes         string `json:"notes"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	o, err := s.opportunity(ctx, args.OpportunityID).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	step := model.Step{Kind: strings.TrimSpace(args.Kind), Date: args.Date, Time: args.Time, Notes: strings.TrimSpace(args.Notes)}
	if step.Kind == "" {
		return mo.Err[any](errors.New("a Step needs its kind, such as \"Casual interview\""))
	}
	if _, err := time.Parse(time.DateOnly, step.Date); err != nil {
		return mo.Err[any](errors.New("a Step's date is YYYY-MM-DD"))
	}
	if _, err := time.Parse("15:04", step.Time); step.Time != "" && err != nil {
		return mo.Err[any](errors.New("a Step's time is HH:MM, or left out"))
	}
	if args.StepID == "" {
		step.ID = bson.NewObjectID()
		o.Steps = append(o.Steps, step)
	} else {
		i := stepIndex(o, args.StepID)
		if i < 0 {
			return mo.Err[any](fmt.Errorf("the Opportunity has no Step with the id %q", args.StepID))
		}
		step.ID = o.Steps[i].ID
		o.Steps[i] = step
	}
	sortSteps(o.Steps)
	return s.replace(ctx, o)
}

func (s *OpportunitiesService) deleteStepTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		OpportunityID string `json:"opportunityId"`
		StepID        string `json:"stepId"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	o, err := s.opportunity(ctx, args.OpportunityID).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	i := stepIndex(o, args.StepID)
	if i < 0 {
		return mo.Err[any](fmt.Errorf("the Opportunity has no Step with the id %q", args.StepID))
	}
	o.Steps = slices.Delete(o.Steps, i, i+1)
	return s.replace(ctx, o)
}

func stepIndex(o model.Opportunity, hex string) int {
	return slices.IndexFunc(o.Steps, func(step model.Step) bool { return step.ID.Hex() == hex })
}

// sortSteps puts a Step with no time first on its date.
func sortSteps(steps []model.Step) {
	slices.SortStableFunc(steps, func(a, b model.Step) int {
		return strings.Compare(a.Date+" "+a.Time, b.Date+" "+b.Time)
	})
}

func (s *OpportunitiesService) replace(ctx context.Context, o model.Opportunity) mo.Result[any] {
	o.UpdatedAt = s.core.Now()
	if err := s.opportunities.Replace(ctx, o).Error(); err != nil {
		return mo.Err[any](err)
	}
	return mo.TupleToResult[any](s.fullJSON(ctx, o).Get())
}

func (s *OpportunitiesService) reopenTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args idArgs
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	o, err := s.opportunity(ctx, args.ID).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	if o.Stage != model.StageClosed || o.Outcome != model.OutcomeFaded {
		return mo.Err[any](errors.New("only a faded Opportunity is reopened"))
	}
	o.Stage, o.Outcome, o.ClosedFrom = o.ClosedFrom, "", ""
	return s.replace(ctx, o)
}

// optional tells a Tool argument left out from one sent as null.
type optional[T any] struct {
	Sent  bool
	Value *T
}

func (o *optional[T]) UnmarshalJSON(b []byte) error {
	o.Sent = true
	if string(b) == "null" {
		return nil
	}
	o.Value = new(T)
	return json.Unmarshal(b, o.Value)
}

// saveOpportunityArgs: a field left out keeps what is stored.
type saveOpportunityArgs struct {
	ID          string                `json:"id"`
	Company     *model.CompanyRefJSON `json:"company"`
	Role        *string               `json:"role"`
	RecruiterID optional[string]      `json:"recruiterId"`
	Stage       *string               `json:"stage"`
	Outcome     *string               `json:"outcome"`
	Interest    *string               `json:"interest"`
	FitNote     *string               `json:"fitNote"`
	Details     *string               `json:"details"`
	Pay         *model.PayJSON        `json:"pay"`
	Conditions  *model.ConditionsJSON `json:"conditions"`
	Perks       *[]string             `json:"perks"`
}

func (s *OpportunitiesService) saveTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args saveOpportunityArgs
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	now := s.core.Now()
	var o model.Opportunity
	if args.ID == "" {
		if args.Company == nil || args.Role == nil || strings.TrimSpace(*args.Role) == "" {
			return mo.Err[any](errors.New("a new Opportunity needs its company and role"))
		}
		o = model.Opportunity{Stage: model.StageIntroduced, Interest: model.InterestNormal, Perks: []string{}, Steps: []model.Step{}, CreatedAt: now}
	} else {
		found, err := s.opportunity(ctx, args.ID).Get()
		if err != nil {
			return mo.Err[any](err)
		}
		o = found
	}
	if err := s.apply(ctx, &o, args); err != nil {
		return mo.Err[any](err)
	}
	o.UpdatedAt = now
	if args.ID == "" {
		inserted, err := s.opportunities.Insert(ctx, o).Get()
		if err != nil {
			return mo.Err[any](err)
		}
		o = inserted
	} else if err := s.opportunities.Replace(ctx, o).Error(); err != nil {
		return mo.Err[any](err)
	}
	return mo.TupleToResult[any](s.fullJSON(ctx, o).Get())
}

// apply makes every check before it stores a new Company args name.
func (s *OpportunitiesService) apply(ctx context.Context, o *model.Opportunity, args saveOpportunityArgs) error {
	if args.Role != nil {
		if o.Role = strings.TrimSpace(*args.Role); o.Role == "" {
			return errors.New("role can't be empty")
		}
	}
	if args.RecruiterID.Sent {
		o.RecruiterID = mo.None[bson.ObjectID]()
		if args.RecruiterID.Value != nil {
			id, err := careerutils.ID("Recruiter", *args.RecruiterID.Value).Get()
			if err != nil {
				return err
			}
			recruiter, err := s.recruiters.GetByID(ctx, id).Get()
			if err != nil {
				return careerutils.Found(err, "Recruiter", *args.RecruiterID.Value)
			}
			o.RecruiterID = mo.Some(recruiter.ID)
		}
	}
	if err := applyStage(o, args.Stage, args.Outcome); err != nil {
		return err
	}
	if args.Interest != nil {
		if !slices.Contains([]string{model.InterestHigh, model.InterestNormal, model.InterestLow}, *args.Interest) {
			return errors.New("interest is high, normal or low")
		}
		o.Interest = *args.Interest
	}
	if args.FitNote != nil {
		o.FitNote = strings.TrimSpace(*args.FitNote)
	}
	if args.Details != nil {
		o.Details = strings.TrimSpace(*args.Details)
	}
	if args.Pay != nil {
		o.Pay = model.Pay{FirstStated: args.Pay.FirstStated, Offered: args.Pay.Offered, BonusIncluded: args.Pay.BonusIncluded}
	}
	if args.Conditions != nil {
		c := args.Conditions
		o.Conditions = model.Conditions{OfficeDays: c.OfficeDays, OfficeLocation: strings.TrimSpace(c.OfficeLocation)}
		if c.Remote != nil {
			if !slices.Contains([]string{model.RemoteFull, model.RemoteHybrid, model.RemoteOffice}, *c.Remote) {
				return errors.New("conditions.remote is remote, hybrid or office")
			}
			o.Conditions.Remote = *c.Remote
		}
		if c.WorkingLanguage != nil {
			if !slices.Contains([]string{model.LanguageJA, model.LanguageEN, model.LanguageMixed}, *c.WorkingLanguage) {
				return errors.New("conditions.workingLanguage is ja, en or mixed")
			}
			o.Conditions.WorkingLanguage = *c.WorkingLanguage
		}
	}
	if args.Perks != nil {
		o.Perks = careerutils.Trimmed(*args.Perks)
	}
	if args.Company != nil {
		company, err := s.company(ctx, *args.Company).Get()
		if err != nil {
			return err
		}
		o.CompanyID = company.ID
	}
	return nil
}

func applyStage(o *model.Opportunity, stage, outcome *string) error {
	// A closed one made faded could be reopened, which only one that went quiet while open may be.
	if o.Stage == model.StageClosed && outcome != nil && *outcome == model.OutcomeFaded && o.Outcome != model.OutcomeFaded {
		return errors.New("a closed Opportunity can't become faded: only one that went quiet while open is")
	}
	if stage != nil && *stage != o.Stage {
		from, to := slices.Index(model.Stages, o.Stage), slices.Index(model.Stages, *stage)
		if to < 0 {
			return errors.New("stage is introduced, in_process, offer or closed")
		}
		if to < from {
			return fmt.Errorf("the Stage never goes back, from %s to %s; only a faded Opportunity is reopened, with career_reopen_opportunity", o.Stage, *stage)
		}
		if *stage == model.StageClosed {
			o.ClosedFrom = o.Stage
		}
		o.Stage = *stage
	}
	if outcome != nil {
		if !slices.Contains(model.Outcomes, *outcome) {
			return errors.New("outcome is accepted, declined, withdrawn, rejected or faded")
		}
		o.Outcome = *outcome
	}
	switch {
	case o.Stage == model.StageClosed && o.Outcome == "":
		return errors.New("closing an Opportunity needs its outcome: accepted, declined, withdrawn, rejected or faded")
	case o.Stage != model.StageClosed && o.Outcome != "":
		return errors.New("only a closed Opportunity has an outcome")
	}
	return nil
}

// company is ref's Company by id, else by name, else a new one it stores.
func (s *OpportunitiesService) company(ctx context.Context, ref model.CompanyRefJSON) mo.Result[model.Company] {
	if ref.ID != "" {
		id, err := careerutils.ID("Company", ref.ID).Get()
		if err != nil {
			return mo.Err[model.Company](err)
		}
		company, err := s.companies.GetByID(ctx, id).Get()
		if err != nil {
			return mo.Err[model.Company](careerutils.Found(err, "Company", ref.ID))
		}
		return mo.Ok(company)
	}
	name := strings.TrimSpace(ref.Name)
	if name == "" {
		return mo.Err[model.Company](errors.New("company is {\"id\"} for an existing one or {\"name\"} for a new one"))
	}
	company := s.companies.GetByName(ctx, name)
	if errors.Is(company.Error(), coreutils.ErrNotFound) {
		return s.companies.Insert(ctx, model.Company{Name: name})
	}
	return company
}

func (s *OpportunitiesService) opportunity(ctx context.Context, hex string) mo.Result[model.Opportunity] {
	id, err := careerutils.ID("Opportunity", hex).Get()
	if err != nil {
		return mo.Err[model.Opportunity](err)
	}
	o, err := s.opportunities.GetByID(ctx, id).Get()
	if err != nil {
		return mo.Err[model.Opportunity](careerutils.Found(err, "Opportunity", hex))
	}
	return mo.Ok(o)
}

func (s *OpportunitiesService) fullJSON(ctx context.Context, o model.Opportunity) mo.Result[model.FullOpportunityJSON] {
	short, err := s.Short(ctx, o).Get()
	if err != nil {
		return mo.Err[model.FullOpportunityJSON](err)
	}
	j := model.FullOpportunityJSON{
		OpportunityJSON: short,
		FitNote:         o.FitNote,
		Details:         o.Details,
		Pay:             careerutils.ToPayJSON(o.Pay),
		Conditions:      careerutils.ToConditionsJSON(o.Conditions),
		Perks:           append([]string{}, o.Perks...),
		Steps:           []model.StepJSON{},
		CreatedAt:       o.CreatedAt,
		UpdatedAt:       o.UpdatedAt,
	}
	for _, step := range o.Steps {
		j.Steps = append(j.Steps, careerutils.ToStepJSON(step))
	}
	return mo.Ok(j)
}

func (s *OpportunitiesService) Short(ctx context.Context, o model.Opportunity) mo.Result[model.OpportunityJSON] {
	company, err := s.companies.GetByID(ctx, o.CompanyID).Get()
	if err != nil {
		return mo.Err[model.OpportunityJSON](err)
	}
	return mo.Ok(careerutils.ToOpportunityJSON(o, company))
}

func (s *OpportunitiesService) ByRecruiter(ctx context.Context, recruiterID bson.ObjectID) mo.Result[[]model.OpportunityJSON] {
	brought, err := s.opportunities.ByRecruiter(ctx, recruiterID).Get()
	if err != nil {
		return mo.Err[[]model.OpportunityJSON](err)
	}
	return s.shortAll(ctx, brought)
}

func (s *OpportunitiesService) shortAll(ctx context.Context, opportunities []model.Opportunity) mo.Result[[]model.OpportunityJSON] {
	all := []model.OpportunityJSON{}
	for _, o := range opportunities {
		short, err := s.Short(ctx, o).Get()
		if err != nil {
			return mo.Err[[]model.OpportunityJSON](err)
		}
		all = append(all, short)
	}
	return mo.Ok(all)
}
