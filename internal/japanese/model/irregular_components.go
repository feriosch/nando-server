package model

import (
	"context"

	"github.com/samber/mo"
)

// IrregularComponentsRepository holds the Components that aren't a Kanji, by keyword.
type IrregularComponentsRepository interface {
	// GetManyByKeywords returns those of keywords that name an irregular Component.
	GetManyByKeywords(ctx context.Context, keywords []string) mo.Result[[]string]
}
