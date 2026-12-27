package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// CompletedLesson is a Lesson the Owner completed.
type CompletedLesson struct {
	Course      string    `bson:"course"` // its folder's name, such as "nisa-investing"
	Lesson      string    `bson:"lesson"` // its file's name without .html, such as "0001-nisa-is-a-box"
	CompletedAt time.Time `bson:"completedAt"`
}

type CompletedLessonsRepository interface {
	// List returns course's, by Lesson name.
	List(ctx context.Context, course string) mo.Result[[]CompletedLesson]
	// Save keeps the earliest time of a Lesson completed more than once.
	Save(ctx context.Context, completed CompletedLesson) mo.Result[bool]
	// Delete isn't an error when the Lesson isn't completed.
	Delete(ctx context.Context, course, lesson string) mo.Result[bool]
}

type CompletedLessonJSON struct {
	Lesson      string    `json:"lesson"`
	CompletedAt time.Time `json:"completedAt"`
}
