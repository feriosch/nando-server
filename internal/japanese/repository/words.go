package repository

import (
	"context"
	"fmt"
	"regexp"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
	"github.com/feriosch/nando-server/internal/japanese/utils"
)

// NewWords returns the WordsRepository over the words collection in db,
// first creating any indexes it lacks.
func NewWords(ctx context.Context, db *mongo.Database) (model.WordsRepository, error) {
	collection := db.Collection("words")
	// One Word per spelling and reading. A kana Word has no hiragana field,
	// which the index takes as null, so kana Words are unique by spelling.
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "word", Value: 1}, {Key: "hiragana", Value: 1}},
		Options: options.Index().SetUnique(true).SetName("spelling_reading"),
	})
	if err != nil {
		return nil, err
	}
	return words{collection: collection}, nil
}

// words is the words collection.
type words struct {
	collection *mongo.Collection
}

// wordDocument is a Word as it is stored.
type wordDocument struct {
	ID       bson.ObjectID  `bson:"_id"`
	Word     string         `bson:"word"`
	Hiragana string         `bson:"hiragana"`
	Spanish  string         `bson:"spanish"`
	Group    string         `bson:"group"`
	Type     map[string]int `bson:"type"`
	Tags     []string       `bson:"tags"`
	// Register is nil while the Word is Unrated.
	Register  *registerDocument `bson:"register"`
	Notes     string            `bson:"notes"`
	Sentences []struct {
		Sentence    string `bson:"sentence"`
		Translation string `bson:"translation"`
	} `bson:"sentences"`
	// Related holds both the Word's sides of its Word Links, which name the
	// other Word by wordId, and its Hints, which have no wordId.
	Related []struct {
		WordID *bson.ObjectID `bson:"wordId"`
		Word   string         `bson:"word"`
		Type   string         `bson:"type"`
		Note   string         `bson:"note"`
		Tags   []string       `bson:"tags"`
	} `bson:"related"`
}

// registerDocument is a Word's Register as it is stored.
type registerDocument struct {
	Medium    int `bson:"medium"`
	Formality int `bson:"formality"`
}

// toRegister is the Register d stores, or nil while the Word is Unrated.
func (d *registerDocument) toRegister() *model.Register {
	if d == nil {
		return nil
	}
	return &model.Register{Medium: d.Medium, Formality: d.Formality}
}

// registerBSON is register as it is stored.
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
	w.Register = d.Register.toRegister()
	for _, s := range d.Sentences {
		w.Sentences = append(w.Sentences, model.Sentence(s))
	}
	for _, rel := range d.Related {
		if rel.WordID == nil {
			w.Hints = append(w.Hints, model.Hint{Text: rel.Word, Note: rel.Note})
			continue
		}
		w.WordLinks = append(w.WordLinks, model.WordLink{WordID: rel.WordID.Hex(), Kind: rel.Type, Note: rel.Note, NuanceTags: rel.Tags})
	}
	return w
}

func (r words) GetManyBySearch(ctx context.Context, q string, limit int) ([]model.Word, error) {
	return r.search(ctx, q, []string{"word", "hiragana", "spanish"}, limit)
}

// searchedFields are the stored fields each WordField is.
var searchedFields = map[model.WordField]string{model.SpellingField: "word", model.SpanishField: "spanish"}

func (r words) GetManyBySearchIn(ctx context.Context, q string, field model.WordField, limit int) ([]model.Word, error) {
	stored, ok := searchedFields[field]
	if !ok {
		return nil, fmt.Errorf("a search can't look in %q alone", field)
	}
	return r.search(ctx, q, []string{stored}, limit)
}

// search returns up to limit Words in which any of fields contains q, ranked
// as GetManyBySearch says.
func (r words) search(ctx context.Context, q string, fields []string, limit int) ([]model.Word, error) {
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
		return nil, err
	}
	return toWords(ctx, cursor)
}

// toWords reads every Word from cursor.
func toWords(ctx context.Context, cursor *mongo.Cursor) ([]model.Word, error) {
	var docs []wordDocument
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}
	list := make([]model.Word, len(docs))
	for i, d := range docs {
		list[i] = d.toWord()
	}
	return list, nil
}

// rowFields projects what a list shows of a Word.
var rowFields = bson.D{{Key: "word", Value: 1}, {Key: "hiragana", Value: 1}, {Key: "spanish", Value: 1}, {Key: "group", Value: 1}, {Key: "register", Value: 1}}

func (r words) GetOneByID(ctx context.Context, id string) (model.Word, error) {
	oid, err := objectID(id)
	if err != nil {
		return model.Word{}, err
	}
	var d wordDocument
	if err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: oid}}).Decode(&d); err != nil {
		return model.Word{}, coreutils.NotFound(err)
	}
	return d.toWord(), nil
}

func (r words) CountTags(ctx context.Context) (wordTags, nuanceTags []model.TagCount, err error) {
	if wordTags, err = r.countTags(ctx, mongo.Pipeline{
		{{Key: "$unwind", Value: "$tags"}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$tags"}, {Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
	}); err != nil {
		return nil, nil, err
	}
	// Only Word Links: a Hint has no wordId, and no Nuance Tags in Nando.
	nuanceTags, err = r.countTags(ctx, mongo.Pipeline{
		{{Key: "$unwind", Value: "$related"}},
		{{Key: "$match", Value: bson.D{{Key: "related.wordId", Value: bson.D{{Key: "$type", Value: "objectId"}}}}}},
		{{Key: "$unwind", Value: "$related.tags"}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$related.tags"}, {Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
	})
	return wordTags, nuanceTags, err
}

// countTags runs pipeline, which groups tags as {_id: tag, count}, and
// returns them most used first, then alphabetically.
func (r words) countTags(ctx context.Context, pipeline mongo.Pipeline) ([]model.TagCount, error) {
	pipeline = append(pipeline, bson.D{{Key: "$sort", Value: bson.D{{Key: "count", Value: -1}, {Key: "_id", Value: 1}}}})
	cursor, err := r.collection.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	var docs []struct {
		Tag   string `bson:"_id"`
		Count int    `bson:"count"`
	}
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}
	counts := make([]model.TagCount, len(docs))
	for i, d := range docs {
		counts[i] = model.TagCount(d)
	}
	return counts, nil
}

func (r words) Insert(ctx context.Context, word model.Word) (string, error) {
	id := bson.NewObjectID()
	doc := bson.D{{Key: "_id", Value: id}, {Key: "word", Value: word.Word}}
	// Stored as benkyo stored them: no hiragana for a kana Word, no notes when
	// there are none.
	if word.Hiragana != "" {
		doc = append(doc, bson.E{Key: "hiragana", Value: word.Hiragana})
	}
	doc = append(doc,
		bson.E{Key: "spanish", Value: word.Spanish},
		bson.E{Key: "type", Value: word.Type},
		bson.E{Key: "group", Value: word.Group},
		bson.E{Key: "tags", Value: word.Tags},
	)
	// An Unrated Word has no register field.
	if word.Register != nil {
		doc = append(doc, bson.E{Key: "register", Value: registerBSON(*word.Register)})
	}
	if word.Notes != "" {
		doc = append(doc, bson.E{Key: "notes", Value: word.Notes})
	}
	doc = append(doc, bson.E{Key: "sentences", Value: sentencesBSON(word.Sentences)}, bson.E{Key: "related", Value: bson.A{}})
	if _, err := r.collection.InsertOne(ctx, doc); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return "", model.ErrWordExists
		}
		return "", err
	}
	return id.Hex(), nil
}

func (r words) Update(ctx context.Context, id string, changes model.WordChanges) error {
	oid, err := objectID(id)
	if err != nil {
		return err
	}
	set, unset := bson.D{}, bson.D{}
	// setOrUnset sets field to value, or removes it if value is "", as benkyo
	// stored a kana Word with no hiragana and a Word without notes.
	setOrUnset := func(field string, value *string) {
		switch {
		case value == nil:
		case *value == "":
			unset = append(unset, bson.E{Key: field, Value: ""})
		default:
			set = append(set, bson.E{Key: field, Value: *value})
		}
	}
	if changes.Word != nil {
		set = append(set, bson.E{Key: "word", Value: *changes.Word})
	}
	setOrUnset("hiragana", changes.Hiragana)
	if changes.Spanish != nil {
		set = append(set, bson.E{Key: "spanish", Value: *changes.Spanish})
	}
	if changes.Type != nil {
		set = append(set, bson.E{Key: "type", Value: changes.Type})
	}
	if changes.Tags != nil {
		set = append(set, bson.E{Key: "tags", Value: *changes.Tags})
	}
	if changes.Register != nil {
		set = append(set, bson.E{Key: "register", Value: registerBSON(*changes.Register)})
	}
	setOrUnset("notes", changes.Notes)
	if changes.Sentences != nil {
		set = append(set, bson.E{Key: "sentences", Value: sentencesBSON(*changes.Sentences)})
	}
	update := bson.D{}
	if len(set) > 0 {
		update = append(update, bson.E{Key: "$set", Value: set})
	}
	if len(unset) > 0 {
		update = append(update, bson.E{Key: "$unset", Value: unset})
	}
	res, err := r.collection.UpdateByID(ctx, oid, update)
	if mongo.IsDuplicateKeyError(err) {
		return model.ErrWordExists
	}
	if err := coreutils.Matched(res, err); err != nil {
		return err
	}
	if len(changes.RemoveTags) == 0 || changes.Tags != nil {
		return nil
	}
	// Only where tags is a list: $pull fails on a Word stored with none.
	_, err = r.collection.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: oid}, {Key: "tags", Value: bson.D{{Key: "$type", Value: "array"}}}},
		bson.D{{Key: "$pull", Value: bson.D{{Key: "tags", Value: bson.D{{Key: "$in", Value: changes.RemoveTags}}}}}})
	return err
}

func (r words) AddWordLinkSide(ctx context.Context, id string, side model.WordLink) (bool, error) {
	oid, err := objectID(id)
	if err != nil {
		return false, err
	}
	other, err := objectID(side.WordID)
	if err != nil {
		return false, err
	}
	filter := bson.D{{Key: "_id", Value: oid}, {Key: "related.wordId", Value: bson.D{{Key: "$ne", Value: other}}}}
	push := bson.D{{Key: "$push", Value: bson.D{{Key: "related", Value: bson.D{
		{Key: "wordId", Value: other},
		{Key: "type", Value: side.Kind},
		{Key: "note", Value: side.Note},
		{Key: "tags", Value: side.NuanceTags},
	}}}}}
	res, err := r.collection.UpdateOne(ctx, filter, push)
	if err != nil {
		return false, err
	}
	return res.ModifiedCount == 1, nil
}

func (r words) UpdateWordLinkSide(ctx context.Context, id, otherID string, changes model.WordLinkChanges) error {
	oid, other, err := objectIDs(id, otherID)
	if err != nil {
		return err
	}
	set := bson.D{}
	if changes.Kind != nil {
		set = append(set, bson.E{Key: "related.$[side].type", Value: *changes.Kind})
	}
	if changes.Note != nil {
		set = append(set, bson.E{Key: "related.$[side].note", Value: *changes.Note})
	}
	if changes.NuanceTags != nil {
		set = append(set, bson.E{Key: "related.$[side].tags", Value: *changes.NuanceTags})
	}
	res, err := r.collection.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: oid}, {Key: "related.wordId", Value: other}},
		bson.D{{Key: "$set", Value: set}},
		options.UpdateOne().SetArrayFilters([]any{bson.D{{Key: "side.wordId", Value: other}}}),
	)
	return coreutils.Matched(res, err)
}

func (r words) RemoveWordLinkSide(ctx context.Context, id, otherID string) (bool, error) {
	oid, other, err := objectIDs(id, otherID)
	if err != nil {
		return false, nil
	}
	res, err := r.collection.UpdateByID(ctx, oid, bson.D{{Key: "$pull", Value: bson.D{{Key: "related", Value: bson.D{{Key: "wordId", Value: other}}}}}})
	if err != nil {
		return false, err
	}
	return res.ModifiedCount == 1, nil
}

// hintWith matches a Hint with text in related: an entry with no wordId.
func hintWith(text string) bson.D {
	return bson.D{{Key: "word", Value: text}, {Key: "wordId", Value: bson.D{{Key: "$exists", Value: false}}}}
}

func (r words) AddHint(ctx context.Context, id string, hint model.Hint) (bool, error) {
	oid, err := objectID(id)
	if err != nil {
		return false, err
	}
	filter := bson.D{{Key: "_id", Value: oid}, {Key: "related", Value: bson.D{{Key: "$not", Value: bson.D{{Key: "$elemMatch", Value: hintWith(hint.Text)}}}}}}
	// Stored as benkyo stored Hints, which the Cards read.
	push := bson.D{{Key: "$push", Value: bson.D{{Key: "related", Value: bson.D{
		{Key: "word", Value: hint.Text},
		{Key: "type", Value: "related"},
		{Key: "note", Value: hint.Note},
		{Key: "tags", Value: bson.A{}},
	}}}}}
	res, err := r.collection.UpdateOne(ctx, filter, push)
	if err != nil {
		return false, err
	}
	return res.ModifiedCount == 1, nil
}

func (r words) RemoveHint(ctx context.Context, id, text string) (bool, error) {
	oid, err := objectID(id)
	if err != nil {
		return false, nil // no Word has that id, so no Hint is removed
	}
	res, err := r.collection.UpdateByID(ctx, oid, bson.D{{Key: "$pull", Value: bson.D{{Key: "related", Value: hintWith(text)}}}})
	if err != nil {
		return false, err
	}
	return res.ModifiedCount == 1, nil
}

func (r words) SetGroup(ctx context.Context, id, group string) error {
	oid, err := objectID(id)
	if err != nil {
		return err
	}
	res, err := r.collection.UpdateByID(ctx, oid, bson.D{{Key: "$set", Value: bson.D{{Key: "group", Value: group}}}})
	return coreutils.Matched(res, err)
}

// pullSideTo is an update removing a side of a Word Link to the Word with oid.
func pullSideTo(oid bson.ObjectID) bson.D {
	return bson.D{{Key: "$pull", Value: bson.D{{Key: "related", Value: bson.D{{Key: "wordId", Value: oid}}}}}}
}

func (r words) RemoveWordLinksTo(ctx context.Context, id string) error {
	oid, err := objectID(id)
	if err != nil {
		return err
	}
	_, err = r.collection.UpdateMany(ctx, bson.D{{Key: "related.wordId", Value: oid}}, pullSideTo(oid))
	return err
}

func (r words) RepointWordLinks(ctx context.Context, fromID, toID string) error {
	from, to, err := objectIDs(fromID, toID)
	if err != nil {
		return err
	}
	// A Word with sides to both keeps its side to toID.
	both := bson.D{{Key: "_id", Value: bson.D{{Key: "$ne", Value: to}}}, {Key: "$and", Value: bson.A{
		bson.D{{Key: "related.wordId", Value: from}},
		bson.D{{Key: "related.wordId", Value: to}},
	}}}
	if _, err := r.collection.UpdateMany(ctx, both, pullSideTo(from)); err != nil {
		return err
	}
	_, err = r.collection.UpdateMany(ctx,
		bson.D{{Key: "_id", Value: bson.D{{Key: "$ne", Value: to}}}, {Key: "related.wordId", Value: from}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "related.$[side].wordId", Value: to}}}},
		options.UpdateMany().SetArrayFilters([]any{bson.D{{Key: "side.wordId", Value: from}}}),
	)
	if err != nil {
		return err
	}
	_, err = r.collection.UpdateByID(ctx, to, pullSideTo(from))
	return err
}

func (r words) Delete(ctx context.Context, id string) error {
	oid, err := objectID(id)
	if err != nil {
		return err
	}
	return coreutils.Deleted(r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: oid}}))
}

// objectID is the ObjectId of a Word's id, or Core's utils.ErrNotFound if it
// isn't one: no Word has it.
func objectID(id string) (bson.ObjectID, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return oid, coreutils.ErrNotFound
	}
	return oid, nil
}

// objectIDs are the ObjectIds of two Words' ids, or Core's utils.ErrNotFound
// if either isn't one.
func objectIDs(id, otherID string) (bson.ObjectID, bson.ObjectID, error) {
	oid, err := objectID(id)
	if err != nil {
		return oid, oid, err
	}
	other, err := objectID(otherID)
	return oid, other, err
}

// sentencesBSON is sentences as they are stored.
func sentencesBSON(sentences []model.Sentence) bson.A {
	stored := bson.A{}
	for _, s := range sentences {
		stored = append(stored, bson.D{{Key: "sentence", Value: s.Sentence}, {Key: "translation", Value: s.Translation}})
	}
	return stored
}

func (r words) GetManyBySpellingOrReading(ctx context.Context, text string) ([]model.Word, error) {
	filter := bson.D{{Key: "$or", Value: bson.A{bson.D{{Key: "word", Value: text}}, bson.D{{Key: "hiragana", Value: text}}}}}
	cursor, err := r.collection.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var docs []wordDocument
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}
	list := make([]model.Word, len(docs))
	for i, d := range docs {
		list[i] = d.toWord()
	}
	return list, nil
}

func (r words) GetManyByIDs(ctx context.Context, ids []string) ([]model.Word, error) {
	oids := bson.A{}
	for _, id := range ids {
		if oid, err := bson.ObjectIDFromHex(id); err == nil {
			oids = append(oids, oid)
		}
	}
	cursor, err := r.collection.Find(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: oids}}}}, options.Find().SetProjection(rowFields))
	if err != nil {
		return nil, err
	}
	return toWords(ctx, cursor)
}

// unratedFilter matches the Unrated Words: those with no register.
func unratedFilter() bson.D {
	return bson.D{{Key: "register", Value: nil}}
}

func (r words) GetManyUnrated(ctx context.Context, limit int) ([]model.Word, error) {
	// _studied is studiedFilter's rule as an expression; change both. $in
	// fails on anything but a list, so tags that isn't one counts as none.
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
		return nil, err
	}
	return toWords(ctx, cursor)
}

func (r words) CountUnrated(ctx context.Context) (int, error) {
	n, err := r.collection.CountDocuments(ctx, unratedFilter())
	return int(n), err
}

func (r words) SetRegisters(ctx context.Context, registers map[string]model.Register, removeTags []string) (int, error) {
	oids := bson.A{}
	rate, pull := []mongo.WriteModel{}, []mongo.WriteModel{}
	for id, register := range registers {
		oid, err := bson.ObjectIDFromHex(id)
		if err != nil {
			return 0, coreutils.ErrNotFound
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
		return 0, nil
	}
	stored, err := r.collection.CountDocuments(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: oids}}}})
	if err != nil {
		return 0, err
	}
	if int(stored) != len(registers) {
		return 0, coreutils.ErrNotFound
	}
	// Without a transaction, a Word deleted after the count is simply not
	// rated: what matched is what was rated.
	rated, err := r.collection.BulkWrite(ctx, rate)
	if err != nil {
		return 0, err
	}
	if len(pull) > 0 {
		if _, err := r.collection.BulkWrite(ctx, pull); err != nil {
			return int(rated.MatchedCount), err
		}
	}
	return int(rated.MatchedCount), nil
}

func (r words) GetManyByKanji(ctx context.Context, kanji string, limit int) ([]model.Word, error) {
	cursor, err := r.collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.D{{Key: "word", Value: bson.D{{Key: "$regex", Value: regexp.QuoteMeta(kanji)}}}}}},
		{{Key: "$addFields", Value: bson.D{{Key: "_length", Value: bson.D{{Key: "$strLenCP", Value: "$word"}}}}}},
		{{Key: "$sort", Value: bson.D{{Key: "_length", Value: 1}, {Key: "word", Value: 1}, {Key: "_id", Value: 1}}}},
		{{Key: "$limit", Value: limit}},
		{{Key: "$project", Value: rowFields}},
	})
	if err != nil {
		return nil, err
	}
	return toWords(ctx, cursor)
}

// cardWordDocument is a Word as its Cards read it: projected as benkyo's JLPT
// deck export projected it, with the Words it has Word Links to looked up.
type cardWordDocument struct {
	ID       bson.ObjectID `bson:"_id"`
	Word     string        `bson:"word"`
	Hiragana string        `bson:"hiragana"`
	Spanish  string        `bson:"spanish"`
	Group    string        `bson:"group"`
	// Type is decoded in order, and its values as stored, which aren't always
	// whole numbers.
	Type        bson.D            `bson:"type"`
	Tags        []string          `bson:"tags"`
	Register    *registerDocument `bson:"register"`
	Notes       string            `bson:"notes"`
	Sentence    string            `bson:"sentence"`
	Translation string            `bson:"translation"`
	// Related holds both the Word's sides of its Word Links and its Hints.
	Related []struct {
		WordID *bson.ObjectID `bson:"wordId"`
		Word   string         `bson:"word"`
		// Type is nil when none is stored.
		Type *string  `bson:"type"`
		Note string   `bson:"note"`
		Tags []string `bson:"tags"`
	} `bson:"related"`
	Linked []struct {
		ID bson.ObjectID `bson:"_id"`
		// Word and Hiragana are nil when not stored, which benkyo told apart
		// from stored empty.
		Word     *string  `bson:"word"`
		Hiragana *string  `bson:"hiragana"`
		Group    string   `bson:"group"`
		Tags     []string `bson:"tags"`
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
		Register:    d.Register.toRegister(),
	}
	for _, e := range d.Type {
		w.PartsOfSpeech = append(w.PartsOfSpeech, model.PartOfSpeech{Key: e.Key, Form: formOf(e.Value)})
	}
	others := map[bson.ObjectID]*model.CardOtherWord{}
	for _, l := range d.Linked {
		// A Word with no kanji spelling is shown by its kana, and one with
		// neither stored by "?", as benkyo did.
		spelling := "?"
		if l.Word != nil && *l.Word != "" {
			spelling = *l.Word
		} else if l.Hiragana != nil {
			spelling = *l.Hiragana
		}
		others[l.ID] = &model.CardOtherWord{Spelling: spelling, Group: l.Group, Tags: l.Tags}
	}
	for _, rel := range d.Related {
		related := model.CardRelated{Text: rel.Word, Kind: "related", Note: rel.Note, NuanceTags: rel.Tags}
		if rel.Type != nil {
			related.Kind = *rel.Type
		}
		if rel.WordID != nil {
			related.Other = others[*rel.WordID]
		}
		w.Related = append(w.Related, related)
	}
	return w
}

// formOf is the Form a stored part of speech's value is, compared as benkyo
// compared it, with Python's ==: true is 1, and a number that isn't whole,
// such as 1.5, is no form.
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

// studiedFilter matches the Words studied for the JLPT: those in the JLPT
// Groups, and any other Word with the jlpt_n1 Word Tag. GetManyUnrated sorts
// by the same rule; change both.
func studiedFilter() bson.D {
	return bson.D{{Key: "$or", Value: bson.A{
		bson.D{{Key: "group", Value: bson.D{{Key: "$in", Value: model.JLPTGroups()}}}},
		bson.D{{Key: "tags", Value: "jlpt_n1"}},
	}}}
}

func (r words) GetIDsWithCards(ctx context.Context) ([]string, error) {
	cursor, err := r.collection.Find(ctx, studiedFilter(), options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var docs []struct {
		ID bson.ObjectID `bson:"_id"`
	}
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}
	ids := make([]string, len(docs))
	for i, d := range docs {
		ids[i] = d.ID.Hex()
	}
	return ids, nil
}

func (r words) GetOneWithCards(ctx context.Context, id string) (model.CardWord, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return model.CardWord{}, coreutils.ErrNotFound
	}
	list, err := r.getCardWords(ctx, bson.D{{Key: "$and", Value: bson.A{bson.D{{Key: "_id", Value: oid}}, studiedFilter()}}})
	if err != nil {
		return model.CardWord{}, err
	}
	if len(list) == 0 {
		return model.CardWord{}, coreutils.ErrNotFound
	}
	return list[0], nil
}

// getCardWords returns, oldest first, the Words that match filter, as their
// Cards read them.
func (r words) getCardWords(ctx context.Context, filter bson.D) ([]model.CardWord, error) {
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
			// The first stored sentence and the first stored translation, each
			// skipping example sentences without one, as benkyo took them.
			{Key: "sentence", Value: bson.D{{Key: "$first", Value: "$sentences.sentence"}}},
			{Key: "translation", Value: bson.D{{Key: "$first", Value: "$sentences.translation"}}},
			{Key: "related", Value: 1},
			{Key: "_linked", Value: 1},
		}}},
	})
	if err != nil {
		return nil, err
	}
	var docs []cardWordDocument
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}
	list := make([]model.CardWord, len(docs))
	for i, d := range docs {
		list[i] = d.toCardWord()
	}
	return list, nil
}
