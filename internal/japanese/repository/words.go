package repository

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
	"github.com/feriosch/nando-server/internal/japanese/utils"
)

func NewWords(ctx context.Context, db *mongo.Database) mo.Result[model.WordsRepository] {
	collection := db.Collection("words")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "word", Value: 1}, {Key: "hiragana", Value: 1}},
		Options: options.Index().SetUnique(true).SetName("spelling_reading"),
	})
	if err != nil {
		return mo.Err[model.WordsRepository](err)
	}
	return mo.Ok[model.WordsRepository](words{collection: collection})
}

type words struct {
	collection *mongo.Collection
}

type wordDocument struct {
	ID       bson.ObjectID  `bson:"_id"`
	Word     string         `bson:"word"`
	Hiragana string         `bson:"hiragana"`
	Spanish  string         `bson:"spanish"`
	Group    string         `bson:"group"`
	Type     map[string]int `bson:"type"`
	Tags     []string       `bson:"tags"`
	// Register is None while the Word is Unrated.
	Register  mo.Option[registerDocument] `bson:"register"`
	Notes     string                      `bson:"notes"`
	Sentences []struct {
		Sentence    string `bson:"sentence"`
		Translation string `bson:"translation"`
	} `bson:"sentences"`
	// Related holds the Word's sides of its Word Links, and its Hints, which have no wordId.
	Related []struct {
		WordID mo.Option[bson.ObjectID] `bson:"wordId"`
		Word   string                   `bson:"word"`
		Type   string                   `bson:"type"`
		Note   string                   `bson:"note"`
		Tags   []string                 `bson:"tags"`
	} `bson:"related"`
}

type registerDocument struct {
	Medium    int `bson:"medium"`
	Formality int `bson:"formality"`
}

func toRegister(d mo.Option[registerDocument]) mo.Option[model.Register] {
	register, ok := d.Get()
	return mo.TupleToOption(model.Register(register), ok)
}

func registerBSON(register model.Register) bson.D {
	return bson.D{{Key: "medium", Value: register.Medium}, {Key: "formality", Value: register.Formality}}
}

func (d wordDocument) toWord() model.Word {
	w := model.Word{
		ID:       d.ID.Hex(),
		Word:     d.Word,
		Hiragana: d.Hiragana,
		Spanish:  d.Spanish,
		Group:    d.Group,
		Type:     d.Type,
		Tags:     d.Tags,
		Notes:    d.Notes,
	}
	w.Register = toRegister(d.Register)
	for _, s := range d.Sentences {
		w.Sentences = append(w.Sentences, model.Sentence(s))
	}
	for _, rel := range d.Related {
		other, ok := rel.WordID.Get()
		if !ok {
			w.Hints = append(w.Hints, model.Hint{Text: rel.Word, Note: rel.Note})
			continue
		}
		w.WordLinks = append(w.WordLinks, model.WordLink{WordID: other.Hex(), Kind: rel.Type, Note: rel.Note, NuanceTags: rel.Tags})
	}
	return w
}

func (r words) GetManyBySearch(ctx context.Context, q string, limit int) mo.Result[[]model.Word] {
	return r.search(ctx, q, []string{"word", "hiragana", "spanish"}, limit)
}

var searchedFields = map[model.WordField]string{model.SpellingField: "word", model.SpanishField: "spanish"}

func (r words) GetManyBySearchIn(ctx context.Context, q string, field model.WordField, limit int) mo.Result[[]model.Word] {
	stored, ok := searchedFields[field]
	if !ok {
		return mo.Err[[]model.Word](fmt.Errorf("a search can't look in %q alone", field))
	}
	return r.search(ctx, q, []string{stored}, limit)
}

// search is GetManyBySearch over fields.
func (r words) search(ctx context.Context, q string, fields []string, limit int) mo.Result[[]model.Word] {
	pattern := utils.SearchPattern(q)
	cursor, err := r.collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: utils.MatchesAny(pattern, fields...)}},
		{{Key: "$addFields", Value: bson.D{
			{Key: "_exact", Value: utils.IsExact(pattern, fields...)},
			{Key: "_length", Value: utils.MatchedLength(pattern, fields...)},
		}}},
		{{Key: "$sort", Value: bson.D{{Key: "_exact", Value: -1}, {Key: "_length", Value: 1}, {Key: "word", Value: 1}, {Key: "_id", Value: 1}}}},
		{{Key: "$limit", Value: limit}},
		{{Key: "$project", Value: rowFields}},
	})
	if err != nil {
		return mo.Err[[]model.Word](err)
	}
	return toWords(ctx, cursor)
}

func toWords(ctx context.Context, cursor *mongo.Cursor) mo.Result[[]model.Word] {
	var docs []wordDocument
	if err := cursor.All(ctx, &docs); err != nil {
		return mo.Err[[]model.Word](err)
	}
	list := make([]model.Word, len(docs))
	for i, d := range docs {
		list[i] = d.toWord()
	}
	return mo.Ok(list)
}

var rowFields = bson.D{{Key: "word", Value: 1}, {Key: "hiragana", Value: 1}, {Key: "spanish", Value: 1}, {Key: "group", Value: 1}, {Key: "register", Value: 1}}

func (r words) GetOneByID(ctx context.Context, id string) mo.Result[model.Word] {
	oid := objectID(id)
	if oid.IsError() {
		return mo.Err[model.Word](oid.Error())
	}
	var d wordDocument
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: oid.MustGet()}}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Word](coreutils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Word](err)
	}
	return mo.Ok(d.toWord())
}

func (r words) CountTags(ctx context.Context) mo.Result[model.TagCounts] {
	wordTags := r.countTags(ctx, mongo.Pipeline{
		{{Key: "$unwind", Value: "$tags"}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$tags"}, {Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
	})
	if wordTags.IsError() {
		return mo.Err[model.TagCounts](wordTags.Error())
	}
	// Only Word Links: a Hint has no wordId, and no Nuance Tags in Nando.
	nuanceTags := r.countTags(ctx, mongo.Pipeline{
		{{Key: "$unwind", Value: "$related"}},
		{{Key: "$match", Value: bson.D{{Key: "related.wordId", Value: bson.D{{Key: "$type", Value: "objectId"}}}}}},
		{{Key: "$unwind", Value: "$related.tags"}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$related.tags"}, {Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
	})
	if nuanceTags.IsError() {
		return mo.Err[model.TagCounts](nuanceTags.Error())
	}
	return mo.Ok(model.TagCounts{WordTags: wordTags.MustGet(), NuanceTags: nuanceTags.MustGet()})
}

// countTags runs pipeline, which groups tags as {_id: tag, count}.
func (r words) countTags(ctx context.Context, pipeline mongo.Pipeline) mo.Result[[]model.TagCount] {
	pipeline = append(pipeline, bson.D{{Key: "$sort", Value: bson.D{{Key: "count", Value: -1}, {Key: "_id", Value: 1}}}})
	cursor, err := r.collection.Aggregate(ctx, pipeline)
	if err != nil {
		return mo.Err[[]model.TagCount](err)
	}
	var docs []struct {
		Tag   string `bson:"_id"`
		Count int    `bson:"count"`
	}
	if err := cursor.All(ctx, &docs); err != nil {
		return mo.Err[[]model.TagCount](err)
	}
	counts := make([]model.TagCount, len(docs))
	for i, d := range docs {
		counts[i] = model.TagCount(d)
	}
	return mo.Ok(counts)
}

func (r words) Insert(ctx context.Context, word model.Word) mo.Result[string] {
	id := bson.NewObjectID()
	doc := bson.D{{Key: "_id", Value: id}, {Key: "word", Value: word.Word}}
	if word.Hiragana != "" {
		doc = append(doc, bson.E{Key: "hiragana", Value: word.Hiragana})
	}
	doc = append(doc,
		bson.E{Key: "spanish", Value: word.Spanish},
		bson.E{Key: "type", Value: word.Type},
		bson.E{Key: "group", Value: word.Group},
		bson.E{Key: "tags", Value: word.Tags},
	)
	if register, ok := word.Register.Get(); ok {
		doc = append(doc, bson.E{Key: "register", Value: registerBSON(register)})
	}
	if word.Notes != "" {
		doc = append(doc, bson.E{Key: "notes", Value: word.Notes})
	}
	doc = append(doc, bson.E{Key: "sentences", Value: sentencesBSON(word.Sentences)}, bson.E{Key: "related", Value: bson.A{}})
	if _, err := r.collection.InsertOne(ctx, doc); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return mo.Err[string](model.ErrWordExists)
		}
		return mo.Err[string](err)
	}
	return mo.Ok(id.Hex())
}

func (r words) Update(ctx context.Context, id string, changes model.WordChanges) mo.Result[bool] {
	oid := objectID(id)
	if oid.IsError() {
		return mo.Err[bool](oid.Error())
	}
	set, unset := bson.D{}, bson.D{}
	// setOrUnset removes field for "", as benkyo stored a kana Word with no hiragana and a Word without notes.
	setOrUnset := func(field string, value mo.Option[string]) {
		v, ok := value.Get()
		switch {
		case !ok:
		case v == "":
			unset = append(unset, bson.E{Key: field, Value: ""})
		default:
			set = append(set, bson.E{Key: field, Value: v})
		}
	}
	if word, ok := changes.Word.Get(); ok {
		set = append(set, bson.E{Key: "word", Value: word})
	}
	setOrUnset("hiragana", changes.Hiragana)
	if spanish, ok := changes.Spanish.Get(); ok {
		set = append(set, bson.E{Key: "spanish", Value: spanish})
	}
	if changes.Type != nil {
		set = append(set, bson.E{Key: "type", Value: changes.Type})
	}
	if tags, ok := changes.Tags.Get(); ok {
		set = append(set, bson.E{Key: "tags", Value: tags})
	}
	if register, ok := changes.Register.Get(); ok {
		set = append(set, bson.E{Key: "register", Value: registerBSON(register)})
	}
	setOrUnset("notes", changes.Notes)
	if sentences, ok := changes.Sentences.Get(); ok {
		set = append(set, bson.E{Key: "sentences", Value: sentencesBSON(sentences)})
	}
	update := bson.D{}
	if len(set) > 0 {
		update = append(update, bson.E{Key: "$set", Value: set})
	}
	if len(unset) > 0 {
		update = append(update, bson.E{Key: "$unset", Value: unset})
	}
	res, err := r.collection.UpdateByID(ctx, oid.MustGet(), update)
	if mongo.IsDuplicateKeyError(err) {
		return mo.Err[bool](model.ErrWordExists)
	}
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](coreutils.ErrNotFound)
	}
	if len(changes.RemoveTags) == 0 || changes.Tags.IsPresent() {
		return mo.Ok(res.Acknowledged)
	}
	// Only where tags is a list: $pull fails on a Word stored with none.
	res, err = r.collection.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: oid.MustGet()}, {Key: "tags", Value: bson.D{{Key: "$type", Value: "array"}}}},
		bson.D{{Key: "$pull", Value: bson.D{{Key: "tags", Value: bson.D{{Key: "$in", Value: changes.RemoveTags}}}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r words) AddWordLinkSide(ctx context.Context, id string, side model.WordLink) mo.Result[bool] {
	ids := objectIDs(id, side.WordID)
	if ids.IsError() {
		return mo.Err[bool](ids.Error())
	}
	oid, other := ids.MustGet()[0], ids.MustGet()[1]
	filter := bson.D{{Key: "_id", Value: oid}, {Key: "related.wordId", Value: bson.D{{Key: "$ne", Value: other}}}}
	push := bson.D{{Key: "$push", Value: bson.D{{Key: "related", Value: bson.D{
		{Key: "wordId", Value: other},
		{Key: "type", Value: side.Kind},
		{Key: "note", Value: side.Note},
		{Key: "tags", Value: side.NuanceTags},
	}}}}}
	res, err := r.collection.UpdateOne(ctx, filter, push)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.ModifiedCount == 1)
}

func (r words) UpdateWordLinkSide(ctx context.Context, id, otherID string, changes model.WordLinkChanges) mo.Result[bool] {
	ids := objectIDs(id, otherID)
	if ids.IsError() {
		return mo.Err[bool](ids.Error())
	}
	oid, other := ids.MustGet()[0], ids.MustGet()[1]
	set := bson.D{}
	if kind, ok := changes.Kind.Get(); ok {
		set = append(set, bson.E{Key: "related.$[side].type", Value: kind})
	}
	if note, ok := changes.Note.Get(); ok {
		set = append(set, bson.E{Key: "related.$[side].note", Value: note})
	}
	if nuanceTags, ok := changes.NuanceTags.Get(); ok {
		set = append(set, bson.E{Key: "related.$[side].tags", Value: nuanceTags})
	}
	res, err := r.collection.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: oid}, {Key: "related.wordId", Value: other}},
		bson.D{{Key: "$set", Value: set}},
		options.UpdateOne().SetArrayFilters([]any{bson.D{{Key: "side.wordId", Value: other}}}),
	)
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](coreutils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r words) RemoveWordLinkSide(ctx context.Context, id, otherID string) mo.Result[bool] {
	ids := objectIDs(id, otherID)
	if ids.IsError() {
		return mo.Ok(false)
	}
	oid, other := ids.MustGet()[0], ids.MustGet()[1]
	res, err := r.collection.UpdateByID(ctx, oid, bson.D{{Key: "$pull", Value: bson.D{{Key: "related", Value: bson.D{{Key: "wordId", Value: other}}}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.ModifiedCount == 1)
}

// hintWith matches a Hint with text: an entry with no wordId.
func hintWith(text string) bson.D {
	return bson.D{{Key: "word", Value: text}, {Key: "wordId", Value: bson.D{{Key: "$exists", Value: false}}}}
}

func (r words) AddHint(ctx context.Context, id string, hint model.Hint) mo.Result[bool] {
	oid := objectID(id)
	if oid.IsError() {
		return mo.Err[bool](oid.Error())
	}
	filter := bson.D{{Key: "_id", Value: oid.MustGet()}, {Key: "related", Value: bson.D{{Key: "$not", Value: bson.D{{Key: "$elemMatch", Value: hintWith(hint.Text)}}}}}}
	// Stored as benkyo stored Hints, which the Cards read.
	push := bson.D{{Key: "$push", Value: bson.D{{Key: "related", Value: bson.D{
		{Key: "word", Value: hint.Text},
		{Key: "type", Value: "related"},
		{Key: "note", Value: hint.Note},
		{Key: "tags", Value: bson.A{}},
	}}}}}
	res, err := r.collection.UpdateOne(ctx, filter, push)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.ModifiedCount == 1)
}

func (r words) RemoveHint(ctx context.Context, id, text string) mo.Result[bool] {
	oid := objectID(id)
	if oid.IsError() {
		return mo.Ok(false) // no Word has that id, so no Hint is removed
	}
	res, err := r.collection.UpdateByID(ctx, oid.MustGet(), bson.D{{Key: "$pull", Value: bson.D{{Key: "related", Value: hintWith(text)}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.ModifiedCount == 1)
}

func (r words) SetGroup(ctx context.Context, id, group string) mo.Result[bool] {
	oid := objectID(id)
	if oid.IsError() {
		return mo.Err[bool](oid.Error())
	}
	res, err := r.collection.UpdateByID(ctx, oid.MustGet(), bson.D{{Key: "$set", Value: bson.D{{Key: "group", Value: group}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](coreutils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func pullSideTo(oid bson.ObjectID) bson.D {
	return bson.D{{Key: "$pull", Value: bson.D{{Key: "related", Value: bson.D{{Key: "wordId", Value: oid}}}}}}
}

func (r words) RemoveWordLinksTo(ctx context.Context, id string) mo.Result[bool] {
	oid := objectID(id)
	if oid.IsError() {
		return mo.Err[bool](oid.Error())
	}
	res, err := r.collection.UpdateMany(ctx, bson.D{{Key: "related.wordId", Value: oid.MustGet()}}, pullSideTo(oid.MustGet()))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r words) RepointWordLinks(ctx context.Context, fromID, toID string) mo.Result[bool] {
	ids := objectIDs(fromID, toID)
	if ids.IsError() {
		return mo.Err[bool](ids.Error())
	}
	from, to := ids.MustGet()[0], ids.MustGet()[1]
	// A Word with sides to both keeps its side to toID.
	both := bson.D{{Key: "_id", Value: bson.D{{Key: "$ne", Value: to}}}, {Key: "$and", Value: bson.A{
		bson.D{{Key: "related.wordId", Value: from}},
		bson.D{{Key: "related.wordId", Value: to}},
	}}}
	if _, err := r.collection.UpdateMany(ctx, both, pullSideTo(from)); err != nil {
		return mo.Err[bool](err)
	}
	_, err := r.collection.UpdateMany(ctx,
		bson.D{{Key: "_id", Value: bson.D{{Key: "$ne", Value: to}}}, {Key: "related.wordId", Value: from}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "related.$[side].wordId", Value: to}}}},
		options.UpdateMany().SetArrayFilters([]any{bson.D{{Key: "side.wordId", Value: from}}}),
	)
	if err != nil {
		return mo.Err[bool](err)
	}
	res, err := r.collection.UpdateByID(ctx, to, pullSideTo(from))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r words) Delete(ctx context.Context, id string) mo.Result[bool] {
	oid := objectID(id)
	if oid.IsError() {
		return mo.Err[bool](oid.Error())
	}
	res, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: oid.MustGet()}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.DeletedCount == 0 {
		return mo.Err[bool](coreutils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

// objectID is Core's utils.ErrNotFound for an id that isn't an ObjectId: no Word has it.
func objectID(id string) mo.Result[bson.ObjectID] {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return mo.Err[bson.ObjectID](coreutils.ErrNotFound)
	}
	return mo.Ok(oid)
}

func objectIDs(id, otherID string) mo.Result[[2]bson.ObjectID] {
	oid := objectID(id)
	if oid.IsError() {
		return mo.Err[[2]bson.ObjectID](oid.Error())
	}
	other := objectID(otherID)
	if other.IsError() {
		return mo.Err[[2]bson.ObjectID](other.Error())
	}
	return mo.Ok([2]bson.ObjectID{oid.MustGet(), other.MustGet()})
}

func sentencesBSON(sentences []model.Sentence) bson.A {
	stored := bson.A{}
	for _, s := range sentences {
		stored = append(stored, bson.D{{Key: "sentence", Value: s.Sentence}, {Key: "translation", Value: s.Translation}})
	}
	return stored
}

func (r words) GetManyBySpellingOrReading(ctx context.Context, text string) mo.Result[[]model.Word] {
	filter := bson.D{{Key: "$or", Value: bson.A{bson.D{{Key: "word", Value: text}}, bson.D{{Key: "hiragana", Value: text}}}}}
	cursor, err := r.collection.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return mo.Err[[]model.Word](err)
	}
	var docs []wordDocument
	if err := cursor.All(ctx, &docs); err != nil {
		return mo.Err[[]model.Word](err)
	}
	list := make([]model.Word, len(docs))
	for i, d := range docs {
		list[i] = d.toWord()
	}
	return mo.Ok(list)
}

func (r words) GetManyByIDs(ctx context.Context, ids []string) mo.Result[[]model.Word] {
	oids := bson.A{}
	for _, id := range ids {
		if oid, err := bson.ObjectIDFromHex(id); err == nil {
			oids = append(oids, oid)
		}
	}
	cursor, err := r.collection.Find(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: oids}}}}, options.Find().SetProjection(rowFields))
	if err != nil {
		return mo.Err[[]model.Word](err)
	}
	return toWords(ctx, cursor)
}

func unratedFilter() bson.D {
	return bson.D{{Key: "register", Value: nil}}
}

func (r words) GetManyUnrated(ctx context.Context, limit int) mo.Result[[]model.Word] {
	// _studied is studiedFilter's rule. $in fails on anything but a list, so tags that isn't one counts as none.
	tags := bson.D{{Key: "$cond", Value: bson.A{bson.D{{Key: "$isArray", Value: "$tags"}}, "$tags", bson.A{}}}}
	cursor, err := r.collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: unratedFilter()}},
		{{Key: "$addFields", Value: bson.D{{Key: "_studied", Value: bson.D{{Key: "$or", Value: bson.A{
			bson.D{{Key: "$in", Value: bson.A{"$group", model.JLPTGroups()}}},
			bson.D{{Key: "$in", Value: bson.A{"jlpt_n1", tags}}},
		}}}}}}},
		{{Key: "$sort", Value: bson.D{{Key: "_studied", Value: -1}, {Key: "_id", Value: 1}}}},
		{{Key: "$limit", Value: limit}},
	})
	if err != nil {
		return mo.Err[[]model.Word](err)
	}
	return toWords(ctx, cursor)
}

func (r words) CountUnrated(ctx context.Context) mo.Result[int] {
	n, err := r.collection.CountDocuments(ctx, unratedFilter())
	if err != nil {
		return mo.Err[int](err)
	}
	return mo.Ok(int(n))
}

func (r words) SetRegisters(ctx context.Context, registers map[string]model.Register, removeTags []string) mo.Result[int] {
	oids := bson.A{}
	rate, pull := []mongo.WriteModel{}, []mongo.WriteModel{}
	for id, register := range registers {
		oid, err := bson.ObjectIDFromHex(id)
		if err != nil {
			return mo.Err[int](coreutils.ErrNotFound)
		}
		oids = append(oids, oid)
		rate = append(rate, mongo.NewUpdateOneModel().
			SetFilter(bson.D{{Key: "_id", Value: oid}}).
			SetUpdate(bson.D{{Key: "$set", Value: bson.D{{Key: "register", Value: registerBSON(register)}}}}))
		if len(removeTags) > 0 {
			// Only where tags is a list: $pull fails on a Word stored with none.
			pull = append(pull, mongo.NewUpdateOneModel().
				SetFilter(bson.D{{Key: "_id", Value: oid}, {Key: "tags", Value: bson.D{{Key: "$type", Value: "array"}}}}).
				SetUpdate(bson.D{{Key: "$pull", Value: bson.D{{Key: "tags", Value: bson.D{{Key: "$in", Value: removeTags}}}}}}))
		}
	}
	if len(rate) == 0 {
		return mo.Ok(0)
	}
	stored, err := r.collection.CountDocuments(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: oids}}}})
	if err != nil {
		return mo.Err[int](err)
	}
	if int(stored) != len(registers) {
		return mo.Err[int](coreutils.ErrNotFound)
	}
	// Without a transaction, a Word deleted after the count is simply not rated: what matched is what was rated.
	rated, err := r.collection.BulkWrite(ctx, rate)
	if err != nil {
		return mo.Err[int](err)
	}
	if len(pull) > 0 {
		if _, err := r.collection.BulkWrite(ctx, pull); err != nil {
			return mo.Err[int](err)
		}
	}
	return mo.Ok(int(rated.MatchedCount))
}

func (r words) GetManyByKanji(ctx context.Context, kanji string, limit int) mo.Result[[]model.Word] {
	cursor, err := r.collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.D{{Key: "word", Value: bson.D{{Key: "$regex", Value: regexp.QuoteMeta(kanji)}}}}}},
		{{Key: "$addFields", Value: bson.D{{Key: "_length", Value: bson.D{{Key: "$strLenCP", Value: "$word"}}}}}},
		{{Key: "$sort", Value: bson.D{{Key: "_length", Value: 1}, {Key: "word", Value: 1}, {Key: "_id", Value: 1}}}},
		{{Key: "$limit", Value: limit}},
		{{Key: "$project", Value: rowFields}},
	})
	if err != nil {
		return mo.Err[[]model.Word](err)
	}
	return toWords(ctx, cursor)
}

// cardWordDocument is projected as benkyo's JLPT deck export projected a Word, with the Words it links to.
type cardWordDocument struct {
	ID       bson.ObjectID `bson:"_id"`
	Word     string        `bson:"word"`
	Hiragana string        `bson:"hiragana"`
	Spanish  string        `bson:"spanish"`
	Group    string        `bson:"group"`
	// Type is decoded in order, and its values as stored, which aren't always whole numbers.
	Type        bson.D                      `bson:"type"`
	Tags        []string                    `bson:"tags"`
	Register    mo.Option[registerDocument] `bson:"register"`
	Notes       string                      `bson:"notes"`
	Sentence    string                      `bson:"sentence"`
	Translation string                      `bson:"translation"`
	Related     []struct {
		WordID mo.Option[bson.ObjectID] `bson:"wordId"`
		Word   string                   `bson:"word"`
		Type   mo.Option[string]        `bson:"type"`
		Note   string                   `bson:"note"`
		Tags   []string                 `bson:"tags"`
	} `bson:"related"`
	Linked []struct {
		ID bson.ObjectID `bson:"_id"`
		// Word and Hiragana are None when not stored, which benkyo told apart from stored empty.
		Word     mo.Option[string] `bson:"word"`
		Hiragana mo.Option[string] `bson:"hiragana"`
		Group    string            `bson:"group"`
		Tags     []string          `bson:"tags"`
	} `bson:"_linked"`
}

func (d cardWordDocument) toCardWord() model.CardWord {
	w := model.CardWord{
		ID:          d.ID.Hex(),
		Word:        d.Word,
		Hiragana:    d.Hiragana,
		Spanish:     d.Spanish,
		Group:       d.Group,
		Tags:        d.Tags,
		Notes:       d.Notes,
		Sentence:    d.Sentence,
		Translation: d.Translation,
		Register:    toRegister(d.Register),
	}
	for _, e := range d.Type {
		w.PartsOfSpeech = append(w.PartsOfSpeech, model.PartOfSpeech{Key: e.Key, Form: formOf(e.Value)})
	}
	others := map[bson.ObjectID]model.CardOtherWord{}
	for _, l := range d.Linked {
		// A Word with no kanji spelling is shown by its kana, and one with neither stored by "?", as benkyo did.
		spelling := "?"
		if word, ok := l.Word.Get(); ok && word != "" {
			spelling = word
		} else if hiragana, ok := l.Hiragana.Get(); ok {
			spelling = hiragana
		}
		others[l.ID] = model.CardOtherWord{Spelling: spelling, Group: l.Group, Tags: l.Tags}
	}
	for _, rel := range d.Related {
		related := model.CardRelated{Text: rel.Word, Kind: rel.Type.OrElse("related"), Note: rel.Note, NuanceTags: rel.Tags}
		if id, ok := rel.WordID.Get(); ok {
			other, stored := others[id]
			related.Other = mo.TupleToOption(other, stored)
		}
		w.Related = append(w.Related, related)
	}
	return w
}

// formOf compares as benkyo did, with Python's ==: true is 1, and a number that isn't whole, such as 1.5, is no form.
func formOf(v any) model.Form {
	var n float64
	switch v := v.(type) {
	case int32:
		n = float64(v)
	case int64:
		n = float64(v)
	case float64:
		n = v
	case bool:
		if v {
			n = 1
		}
	}
	switch form := model.Form(n); form {
	case model.PlainForm, model.ToForm, model.TekiForm:
		if float64(form) == n {
			return form
		}
	}
	return model.NoForm
}

// studiedFilter is model.StudiedForJLPT's rule.
func studiedFilter() bson.D {
	return bson.D{{Key: "$or", Value: bson.A{
		bson.D{{Key: "group", Value: bson.D{{Key: "$in", Value: model.JLPTGroups()}}}},
		bson.D{{Key: "tags", Value: "jlpt_n1"}},
	}}}
}

func (r words) GetIDsWithCards(ctx context.Context) mo.Result[[]string] {
	cursor, err := r.collection.Find(ctx, studiedFilter(), options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return mo.Err[[]string](err)
	}
	var docs []struct {
		ID bson.ObjectID `bson:"_id"`
	}
	if err := cursor.All(ctx, &docs); err != nil {
		return mo.Err[[]string](err)
	}
	ids := make([]string, len(docs))
	for i, d := range docs {
		ids[i] = d.ID.Hex()
	}
	return mo.Ok(ids)
}

func (r words) GetOneWithCards(ctx context.Context, id string) mo.Result[model.CardWord] {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return mo.Err[model.CardWord](coreutils.ErrNotFound)
	}
	list := r.getCardWords(ctx, bson.D{{Key: "$and", Value: bson.A{bson.D{{Key: "_id", Value: oid}}, studiedFilter()}}})
	if list.IsError() {
		return mo.Err[model.CardWord](list.Error())
	}
	if len(list.MustGet()) == 0 {
		return mo.Err[model.CardWord](coreutils.ErrNotFound)
	}
	return mo.Ok(list.MustGet()[0])
}

// getCardWords returns them oldest first.
func (r words) getCardWords(ctx context.Context, filter bson.D) mo.Result[[]model.CardWord] {
	cursor, err := r.collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: filter}},
		{{Key: "$sort", Value: bson.D{{Key: "_id", Value: 1}}}},
		{{Key: "$lookup", Value: bson.D{
			{Key: "from", Value: "words"},
			{Key: "localField", Value: "related.wordId"},
			{Key: "foreignField", Value: "_id"},
			{Key: "as", Value: "_linked"},
			{Key: "pipeline", Value: mongo.Pipeline{{{Key: "$project", Value: bson.D{
				{Key: "word", Value: 1}, {Key: "hiragana", Value: 1}, {Key: "group", Value: 1}, {Key: "tags", Value: 1},
			}}}}},
		}}},
		{{Key: "$project", Value: bson.D{
			{Key: "word", Value: 1},
			{Key: "hiragana", Value: 1},
			{Key: "spanish", Value: 1},
			{Key: "group", Value: 1},
			{Key: "type", Value: 1},
			{Key: "tags", Value: 1},
			{Key: "register", Value: 1},
			{Key: "notes", Value: 1},
			// The first stored sentence and the first stored translation, each skipping those without one, as benkyo did.
			{Key: "sentence", Value: bson.D{{Key: "$first", Value: "$sentences.sentence"}}},
			{Key: "translation", Value: bson.D{{Key: "$first", Value: "$sentences.translation"}}},
			{Key: "related", Value: 1},
			{Key: "_linked", Value: 1},
		}}},
	})
	if err != nil {
		return mo.Err[[]model.CardWord](err)
	}
	var docs []cardWordDocument
	if err := cursor.All(ctx, &docs); err != nil {
		return mo.Err[[]model.CardWord](err)
	}
	list := make([]model.CardWord, len(docs))
	for i, d := range docs {
		list[i] = d.toCardWord()
	}
	return mo.Ok(list)
}
