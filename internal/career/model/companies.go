package model

import (
	"context"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Company is an employer put to the Owner in at least one Opportunity.
type Company struct {
	ID          bson.ObjectID `bson:"_id,omitempty"`
	Name        string        `bson:"name"`
	LinkedInURL string        `bson:"linkedInUrl"`
	WebsiteURL  string        `bson:"websiteUrl"`
	Brief       string        `bson:"brief"` // the Company Brief
	Notes       string        `bson:"notes"`
}

type CompaniesRepository interface {
	Insert(ctx context.Context, company Company) mo.Result[Company]
	GetByID(ctx context.Context, id bson.ObjectID) mo.Result[Company]
	// GetByName ignores case.
	GetByName(ctx context.Context, name string) mo.Result[Company]
	Replace(ctx context.Context, company Company) mo.Result[bool]
	// Search is by name containing query, ignoring case.
	Search(ctx context.Context, query string) mo.Result[[]Company]
}

// CompanyRefJSON names an existing Company by id or, when sent, a new one by name.
type CompanyRefJSON struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
}

type CompanyJSON struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	LinkedInURL   string            `json:"linkedInUrl"`
	WebsiteURL    string            `json:"websiteUrl"`
	Brief         string            `json:"brief"`
	Notes         string            `json:"notes"`
	Opportunities []OpportunityJSON `json:"opportunities"`
}

type OpportunityPageCompanyJSON struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	LinkedInURL string `json:"linkedInUrl"`
	WebsiteURL  string `json:"websiteUrl"`
	Brief       string `json:"brief"`
}
