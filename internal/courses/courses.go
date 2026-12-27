// Package courses is the Module that remembers which Lessons of their courses the Owner completed (ADR 0024). The
// lesson pages at learning.<DOMAIN> are its only client.
package courses

import (
	"context"
	"net/http"

	"go.mongodb.org/mongo-driver/v2/mongo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/courses/repository"
	"github.com/feriosch/nando-server/internal/courses/service"
)

type Module struct {
	completedLessons *service.CompletedLessonsService
}

// NewCoursesModule returns the Module over db, its own database.
func NewCoursesModule(ctx context.Context, db *mongo.Database, core coremodel.CoreService) (*Module, error) {
	completed := repository.NewCompletedLessons(ctx, db)
	if completed.IsError() {
		return nil, completed.Error()
	}
	return &Module{completedLessons: service.NewCompletedLessons(completed.MustGet(), core)}, nil
}

func (m *Module) Routes(mux *http.ServeMux) {
	m.completedLessons.Routes(mux)
}
