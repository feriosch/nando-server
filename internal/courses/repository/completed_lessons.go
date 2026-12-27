package repository

import (
	"context"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/courses/model"
)

func NewCompletedLessons(ctx context.Context, db *mongo.Database) mo.Result[model.CompletedLessonsRepository] {
	collection := db.Collection("completed_lessons")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "course", Value: 1}, {Key: "lesson", Value: 1}}, Options: options.Index().SetUnique(true),
	})
	if err != nil {
		return mo.Err[model.CompletedLessonsRepository](err)
	}
	return mo.Ok[model.CompletedLessonsRepository](completedLessons{collection: collection})
}

type completedLessons struct {
	collection *mongo.Collection
}

func (r completedLessons) List(ctx context.Context, course string) mo.Result[[]model.CompletedLesson] {
	var list []model.CompletedLesson
	cursor, err := r.collection.Find(ctx, bson.D{{Key: "course", Value: course}}, options.Find().SetSort(bson.D{{Key: "lesson", Value: 1}}))
	if err == nil {
		err = cursor.All(ctx, &list)
	}
	return mo.TupleToResult(list, err)
}

func (r completedLessons) Save(ctx context.Context, completed model.CompletedLesson) mo.Result[bool] {
	_, err := r.collection.UpdateOne(ctx, key(completed.Course, completed.Lesson),
		bson.D{{Key: "$min", Value: bson.D{{Key: "completedAt", Value: completed.CompletedAt}}}}, options.UpdateOne().SetUpsert(true))
	return mo.TupleToResult(err == nil, err)
}

func (r completedLessons) Delete(ctx context.Context, course, lesson string) mo.Result[bool] {
	_, err := r.collection.DeleteOne(ctx, key(course, lesson))
	return mo.TupleToResult(err == nil, err)
}

func key(course, lesson string) bson.D {
	return bson.D{{Key: "course", Value: course}, {Key: "lesson", Value: lesson}}
}
