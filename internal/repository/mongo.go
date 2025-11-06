package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"go.mongodb.org/mongo-driver/mongo/readpref"
	"go.mongodb.org/mongo-driver/mongo/writeconcern"

	"events-service/internal/domain"
)

// MongoRepository implements EventRepository interface using MongoDB
type MongoRepository struct {
	collection *mongo.Collection
}

// NewMongoRepository creates a new MongoDB repository instance with write concern configured
func NewMongoRepository(collection *mongo.Collection) *MongoRepository {
	writeConcern := writeconcern.New(writeconcern.WMajority())
	opts := options.Collection().SetWriteConcern(writeConcern)

	var coll *mongo.Collection
	if opts != nil {
		coll = collection.Database().Collection(collection.Name(), opts)
	} else {
		coll = collection
	}

	return &MongoRepository{
		collection: coll,
	}
}

// ListEvents retrieves events from the database based on the provided filter
func (r *MongoRepository) ListEvents(ctx context.Context, filter domain.ListFilter) ([]domain.Event, error) {
	findFilter := bson.D{}
	if filter.Type != "" {
		findFilter = append(findFilter, bson.E{Key: "type", Value: filter.Type})
	}

	opts := options.Find().SetSort(bson.D{{Key: "started_at", Value: -1}})
	if filter.Offset > 0 {
		opts.SetSkip(filter.Offset)
	}
	if filter.Limit > 0 {
		opts.SetLimit(filter.Limit)
	}

	cur, err := r.collection.Find(ctx, findFilter, opts)
	if err != nil {
		return nil, fmt.Errorf("find events: %w", err)
	}
	defer cur.Close(ctx)

	var docs []mongoEvent
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("decode events: %w", err)
	}

	events := make([]domain.Event, 0, len(docs))
	for _, doc := range docs {
		events = append(events, doc.toDomain())
	}
	return events, nil
}

func (r *MongoRepository) FindActiveByType(ctx context.Context, eventType string) (*domain.Event, error) {
	var doc mongoEvent
	err := r.collection.FindOne(ctx, bson.M{
		"type":  eventType,
		"state": domain.EventStateStarted,
	}).Decode(&doc)

	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find active: %w", err)
	}
	event := doc.toDomain()
	return &event, nil
}

func (r *MongoRepository) InsertEvent(ctx context.Context, event *domain.Event) error {
	doc, err := newMongoEvent(event)
	if err != nil {
		return err
	}

	_, err = r.collection.InsertOne(ctx, doc)
	if mongo.IsDuplicateKeyError(err) {
		return domain.ErrDuplicateActive
	}
	if err != nil {
		return fmt.Errorf("insert event: %w", err)
	}

	event.ID = doc.ID.Hex()
	return nil
}

func (r *MongoRepository) FinishEvent(ctx context.Context, eventType string, finishedAt time.Time) (*domain.Event, error) {
	update := bson.M{
		"$set": bson.M{
			"state":       domain.EventStateFinished,
			"finished_at": finishedAt,
		},
	}
	opts := options.FindOneAndUpdate().
		SetReturnDocument(options.After)

	var doc mongoEvent
	err := r.collection.FindOneAndUpdate(ctx, bson.M{
		"type":  eventType,
		"state": domain.EventStateStarted,
	}, update, opts).Decode(&doc)

	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("finish event: %w", err)
	}

	event := doc.toDomain()
	return &event, nil
}

func (r *MongoRepository) Ping(ctx context.Context) error {
	return r.collection.Database().Client().Ping(ctx, readpref.Primary())
}

func (r *MongoRepository) Close(ctx context.Context) error {
	return r.collection.Database().Client().Disconnect(ctx)
}

type mongoEvent struct {
	ID         primitive.ObjectID `bson:"_id,omitempty"`
	Type       string             `bson:"type"`
	State      domain.EventState  `bson:"state"`
	StartedAt  time.Time          `bson:"started_at"`
	FinishedAt *time.Time         `bson:"finished_at,omitempty"`
}

func newMongoEvent(event *domain.Event) (*mongoEvent, error) {
	doc := &mongoEvent{
		Type:       event.Type,
		State:      event.State,
		StartedAt:  event.StartedAt,
		FinishedAt: event.FinishedAt,
	}

	if event.ID != "" {
		id, err := primitive.ObjectIDFromHex(event.ID)
		if err != nil {
			return nil, fmt.Errorf("invalid event id: %w", err)
		}
		doc.ID = id
	} else {
		doc.ID = primitive.NewObjectID()
	}

	return doc, nil
}

func (e *mongoEvent) toDomain() domain.Event {
	id := ""
	if e.ID != primitive.NilObjectID {
		id = e.ID.Hex()
	}
	return domain.Event{
		ID:         id,
		Type:       e.Type,
		State:      e.State,
		StartedAt:  e.StartedAt,
		FinishedAt: e.FinishedAt,
	}
}
