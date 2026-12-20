package model

import (
	"context"

	"github.com/samber/mo"
)

// Group is the one place a Word is filed.
type Group struct {
	// Key is such as "jlpt_n2".
	Key string
	// Name is such as "JLPT N2".
	Name     string
	ImageURL string
}

type GroupsRepository interface {
	GetOneByKey(ctx context.Context, key string) mo.Result[Group]
}

type GroupJSON struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	// A pointer, as a mo.Option would write "&" as & in a Tool's answer.
	ImageURL *string `json:"imageUrl"`
}
