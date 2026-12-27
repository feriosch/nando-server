package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/career/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

// NewConversations indexes the thread ids, one Conversation per thread.
func NewConversations(ctx context.Context, db *mongo.Database) mo.Result[model.ConversationsRepository] {
	collection := db.Collection("conversations")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "threadId", Value: 1}},
		Options: options.Index().SetUnique(true),
	})
	if err != nil {
		return mo.Err[model.ConversationsRepository](err)
	}
	return mo.Ok[model.ConversationsRepository](conversations{collection: collection})
}

var notMarkedReplied = bson.E{Key: "suggestedReply.markedRepliedAt", Value: bson.D{{Key: "$exists", Value: false}}}

type conversations struct {
	collection *mongo.Collection
}

func (r conversations) AddMessages(ctx context.Context, update model.ThreadUpdate) mo.Result[model.Added] {
	var held model.Conversation
	err := r.collection.FindOne(ctx, bson.D{{Key: "threadId", Value: update.ThreadID}}).Decode(&held)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Added](err)
	}
	// One sent on the other channel would mix the two threads' messages.
	if err == nil && held.Channel != update.Channel {
		return mo.Err[model.Added](fmt.Errorf("thread %s is a Conversation on another channel", update.ThreadID))
	}
	if held.Ignored {
		return mo.Ok(model.Added{ConversationID: held.ID, Ignored: true})
	}
	// Each new message once, even if the Sync sent it twice.
	var added []model.Message
	for _, m := range update.Messages {
		isHeld := func(h model.Message) bool { return sameMessage(h, m) }
		if !slices.ContainsFunc(held.Messages, isHeld) && !slices.ContainsFunc(added, isHeld) {
			added = append(added, m)
		}
	}

	// A Sync that leaves out the URL or the person keeps what Nando has.
	set := bson.D{}
	if update.URL != "" {
		set = append(set, bson.E{Key: "url", Value: update.URL})
	}
	if update.Person != (model.Person{}) {
		set = append(set, bson.E{Key: "person", Value: update.Person})
	}
	onInsert := bson.D{{Key: "ignored", Value: false}}
	if update.Channel != "" {
		onInsert = append(onInsert, bson.E{Key: "channel", Value: update.Channel})
	}
	if update.Subject != "" {
		set = append(set, bson.E{Key: "subject", Value: update.Subject})
	}
	change := bson.D{{Key: "$setOnInsert", Value: onInsert}}
	if len(set) > 0 {
		change = append(change, bson.E{Key: "$set", Value: set})
	}
	if len(added) > 0 {
		newest := added[0].SentAt
		for _, m := range added[1:] {
			if m.SentAt.After(newest) {
				newest = m.SentAt
			}
		}
		change = append(change,
			bson.E{Key: "$push", Value: bson.D{{Key: "messages", Value: bson.D{{Key: "$each", Value: added}}}}},
			bson.E{Key: "$max", Value: bson.D{{Key: "newest", Value: newest}}},
		)
	}
	var after model.Conversation
	err = r.collection.FindOneAndUpdate(ctx, bson.D{{Key: "threadId", Value: update.ThreadID}}, change,
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After).
			SetProjection(bson.D{{Key: "messages", Value: 0}})).Decode(&after)
	if err != nil {
		return mo.Err[model.Added](err)
	}
	if err := r.removeAnsweredReply(ctx, after.ID, added); err != nil {
		return mo.Err[model.Added](err)
	}
	fromOther := slices.ContainsFunc(added, func(m model.Message) bool { return m.From == model.MessageFromOther })
	return mo.Ok(model.Added{ConversationID: after.ID, Stored: len(added), RecruiterID: after.RecruiterID, FromOther: fromOther})
}

// removeAnsweredReply removes a Suggested Reply older than an added message of the Owner's: they replied themselves.
func (r conversations) removeAnsweredReply(ctx context.Context, id bson.ObjectID, added []model.Message) error {
	var ownerNewest time.Time
	for _, m := range added {
		if m.From == model.MessageFromOwner && m.SentAt.After(ownerNewest) {
			ownerNewest = m.SentAt
		}
	}
	if ownerNewest.IsZero() {
		return nil
	}
	_, err := r.collection.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: id}, {Key: "suggestedReply.answers", Value: bson.D{{Key: "$lt", Value: ownerNewest}}}},
		bson.D{{Key: "$unset", Value: bson.D{{Key: "suggestedReply", Value: ""}}}},
	)
	return err
}

func (r conversations) GetByID(ctx context.Context, id bson.ObjectID) mo.Result[model.Conversation] {
	return conversationFrom(r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}))
}

func (r conversations) Threads(ctx context.Context) mo.Result[[]model.Conversation] {
	return r.find(ctx, bson.D{{Key: "channel", Value: bson.D{{Key: "$ne", Value: model.ChannelGmail}}}},
		options.Find().SetProjection(bson.D{{Key: "messages", Value: 0}}))
}

func (r conversations) GmailThreads(ctx context.Context) mo.Result[[]model.Conversation] {
	return r.find(ctx, bson.D{{Key: "channel", Value: model.ChannelGmail}},
		options.Find().SetProjection(bson.D{{Key: "messages", Value: 0}}))
}

func (r conversations) find(ctx context.Context, filter bson.D, opts ...options.Lister[options.FindOptions]) mo.Result[[]model.Conversation] {
	cursor, err := r.collection.Find(ctx, filter, opts...)
	if err != nil {
		return mo.Err[[]model.Conversation](err)
	}
	found := []model.Conversation{}
	if err := cursor.All(ctx, &found); err != nil {
		return mo.Err[[]model.Conversation](err)
	}
	return mo.Ok(found)
}

func conversationFrom(found *mongo.SingleResult) mo.Result[model.Conversation] {
	var c model.Conversation
	err := found.Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Conversation](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Conversation](err)
	}
	return mo.Ok(c)
}

// sameMessage is by LinkedIn or Gmail id, else by sender, time and text. MongoDB keeps times to the millisecond.
func sameMessage(held, m model.Message) bool {
	if held.LinkedInID != "" && m.LinkedInID != "" {
		return held.LinkedInID == m.LinkedInID
	}
	if held.GmailID != "" && m.GmailID != "" {
		return held.GmailID == m.GmailID
	}
	return held.From == m.From && held.Text == m.Text &&
		held.SentAt.Truncate(time.Millisecond).Equal(m.SentAt.Truncate(time.Millisecond))
}

func (r conversations) Ignore(ctx context.Context, id bson.ObjectID) mo.Result[model.Conversation] {
	return conversationFrom(r.collection.FindOneAndUpdate(ctx,
		bson.D{{Key: "_id", Value: id}},
		bson.D{
			{Key: "$set", Value: bson.D{{Key: "ignored", Value: true}, {Key: "messages", Value: bson.A{}}}},
			{Key: "$unset", Value: bson.D{
				{Key: "url", Value: ""},
				{Key: "subject", Value: ""},
				{Key: "person", Value: ""},
				{Key: "recruiterId", Value: ""},
				{Key: "suggestedReply", Value: ""},
			}},
		},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	))
}

func (r conversations) File(ctx context.Context, id, recruiterID bson.ObjectID) mo.Result[model.Conversation] {
	return conversationFrom(r.collection.FindOneAndUpdate(ctx,
		bson.D{{Key: "_id", Value: id}, {Key: "ignored", Value: false}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "recruiterId", Value: recruiterID}}}},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	))
}

func (r conversations) ByRecruiter(ctx context.Context, recruiterID bson.ObjectID) mo.Result[[]model.Conversation] {
	return r.find(ctx, bson.D{{Key: "recruiterId", Value: recruiterID}})
}

func (r conversations) WithSuggestedReply(ctx context.Context, kinds []string) mo.Result[[]model.Conversation] {
	return r.find(ctx, bson.D{
		{Key: "recruiterId", Value: bson.D{{Key: "$exists", Value: true}}},
		{Key: "suggestedReply.kind", Value: bson.D{{Key: "$in", Value: kinds}}},
		notMarkedReplied,
	})
}

func (r conversations) SetSuggestedReply(ctx context.Context, id bson.ObjectID, reply model.SuggestedReply) mo.Result[model.Conversation] {
	return conversationFrom(r.collection.FindOneAndUpdate(ctx,
		bson.D{{Key: "_id", Value: id}, {Key: "ignored", Value: false}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "suggestedReply", Value: reply}}}},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	))
}

func (r conversations) WithWaitingReplyBefore(ctx context.Context, before time.Time) mo.Result[[]model.Conversation] {
	return r.find(ctx, bson.D{
		{Key: "suggestedReply.kind", Value: bson.D{{Key: "$in", Value: model.WaitingReplyKinds}}},
		{Key: "suggestedReply.answers", Value: bson.D{{Key: "$lt", Value: before}}},
		notMarkedReplied,
	})
}

func (r conversations) MakeReplyLate(ctx context.Context, id bson.ObjectID, reply model.SuggestedReply) mo.Result[bool] {
	result, err := r.collection.UpdateOne(ctx, unchangedReply(id, reply),
		bson.D{{Key: "$set", Value: bson.D{{Key: "suggestedReply.kind", Value: model.ReplyLate}}}},
	)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(result.ModifiedCount == 1)
}

func (r conversations) DropReply(ctx context.Context, id bson.ObjectID, reply model.SuggestedReply) mo.Result[bool] {
	result, err := r.collection.UpdateOne(ctx, unchangedReply(id, reply),
		bson.D{{Key: "$unset", Value: bson.D{{Key: "suggestedReply", Value: ""}}}},
	)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(result.ModifiedCount == 1)
}

// unchangedReply matches while the Suggested Reply is still reply, as it was read, and not marked replied.
func unchangedReply(id bson.ObjectID, reply model.SuggestedReply) bson.D {
	return bson.D{
		{Key: "_id", Value: id},
		{Key: "suggestedReply.kind", Value: reply.Kind},
		{Key: "suggestedReply.writtenAt", Value: reply.WrittenAt},
		notMarkedReplied,
	}
}

func (r conversations) MarkReplied(ctx context.Context, id bson.ObjectID, reply model.SuggestedReply, at time.Time) mo.Result[bool] {
	res, err := r.collection.UpdateOne(ctx,
		bson.D{
			{Key: "_id", Value: id},
			{Key: "suggestedReply.writtenAt", Value: reply.WrittenAt},
			notMarkedReplied,
		},
		bson.D{{Key: "$set", Value: bson.D{{Key: "suggestedReply.markedRepliedAt", Value: at}}}},
	)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r conversations) UnmarkReplied(ctx context.Context, id bson.ObjectID) mo.Result[bool] {
	res, err := r.collection.UpdateByID(ctx, id, bson.D{{Key: "$unset", Value: bson.D{{Key: "suggestedReply.markedRepliedAt", Value: ""}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r conversations) MarkFollowedUp(ctx context.Context, id bson.ObjectID, sentAt time.Time) mo.Result[bool] {
	res, err := r.collection.UpdateByID(ctx, id, bson.D{{Key: "$set", Value: bson.D{{Key: "followedUp", Value: sentAt}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r conversations) AnyAnswerFromSync(ctx context.Context, syncID bson.ObjectID) mo.Result[bool] {
	err := r.collection.FindOne(ctx,
		bson.D{{Key: "suggestedReply.kind", Value: model.ReplyAnswer}, {Key: "suggestedReply.syncId", Value: syncID}, notMarkedReplied},
		options.FindOne().SetProjection(bson.D{{Key: "_id", Value: 1}}),
	).Err()
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Ok(false)
	}
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(true)
}

func (r conversations) WaitingRecruiters(ctx context.Context, since time.Time) mo.Result[int] {
	waiting, err := r.collection.Distinct(ctx, "recruiterId", bson.D{
		{Key: "recruiterId", Value: bson.D{{Key: "$exists", Value: true}}},
		{Key: "suggestedReply.kind", Value: bson.D{{Key: "$in", Value: model.WaitingReplyKinds}}},
		{Key: "suggestedReply.answers", Value: bson.D{{Key: "$gte", Value: since}}},
		notMarkedReplied,
	}).Raw()
	if err != nil {
		return mo.Err[int](err)
	}
	values, err := waiting.Values()
	if err != nil {
		return mo.Err[int](err)
	}
	return mo.Ok(len(values))
}
