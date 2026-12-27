package utils

import (
	"cmp"
	"slices"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/career/model"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// Furthest along first.
var stageRank = map[string]int{model.StageOffer: 0, model.StageInProcess: 1, model.StageIntroduced: 2}

var interestRank = map[string]int{model.InterestHigh: 0, model.InterestNormal: 1, model.InterestLow: 2}

// Rank sorts open Opportunities top first; see info.md. The fit note is never used.
func Rank(opportunities []model.Opportunity, today coremodel.Day) {
	slices.SortStableFunc(opportunities, func(a, b model.Opportunity) int {
		if c := cmp.Compare(interestRank[a.Interest], interestRank[b.Interest]); c != 0 {
			return c
		}
		if c := cmp.Compare(stageRank[a.Stage], stageRank[b.Stage]); c != 0 {
			return c
		}
		if a.Stage == model.StageInProcess {
			if c := compareNextSteps(NextStep(a, today), NextStep(b, today)); c != 0 {
				return c
			}
		}
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
}

// compareNextSteps puts none last.
func compareNextSteps(a, b mo.Option[model.Step]) int {
	switch {
	case a.IsAbsent() && b.IsAbsent():
		return 0
	case a.IsAbsent():
		return 1
	case b.IsAbsent():
		return -1
	}
	return cmp.Compare(when(a.MustGet()), when(b.MustGet()))
}

// when sorts a Step with no time first on its date.
func when(step model.Step) string {
	return step.Date + " " + step.Time
}

// NextStep is o's first Step, by date and time, dated today or later.
func NextStep(o model.Opportunity, today coremodel.Day) mo.Option[model.Step] {
	next := mo.None[model.Step]()
	for _, step := range o.Steps {
		if step.Date < string(today) {
			continue
		}
		if next.IsAbsent() || when(step) < when(next.MustGet()) {
			next = mo.Some(step)
		}
	}
	return next
}
