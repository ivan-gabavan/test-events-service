// Package testutil provides test utilities for integration and unit tests.
// All functions in this package are used in tests, even if static analysis tools report them as dead code.
package testutil

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mongodb"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"events-service/internal/domain"
	"events-service/internal/repository"
)

type TestDB struct {
	Client     *mongo.Client
	Database   *mongo.Database
	Collection *mongo.Collection
	Repository domain.EventRepository
	Container  testcontainers.Container
}

func SetupTestDB(t *testing.T) *TestDB {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	container, err := mongodb.RunContainer(ctx,
		testcontainers.WithImage("mongo:7"),
	)
	require.NoError(t, err)

	connStr, err := container.ConnectionString(ctx)
	require.NoError(t, err)

	client, err := mongo.Connect(ctx, options.Client().ApplyURI(connStr))
	require.NoError(t, err)

	dbName := "test_events"
	db := client.Database(dbName)

	coll := db.Collection("events")

	indexModel := mongo.IndexModel{
		Keys: bson.D{
			{Key: "type", Value: 1},
			{Key: "state", Value: 1},
		},
		Options: options.Index().
			SetUnique(true).
			SetPartialFilterExpression(bson.D{{Key: "state", Value: 0}}),
	}
	_, err = coll.Indexes().CreateOne(ctx, indexModel)
	if err != nil && !strings.Contains(err.Error(), "already exists") {
		require.NoError(t, err)
	}
	repo := repository.NewMongoRepository(coll)

	return &TestDB{
		Client:     client,
		Database:   db,
		Collection: coll,
		Repository: repo,
		Container:  container,
	}
}

func (db *TestDB) Cleanup() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if db.Repository != nil {
		_ = db.Repository.Close(ctx)
	}
	if db.Container != nil {
		_ = db.Container.Terminate(ctx)
	}
}

type Clock struct {
	mu    sync.Mutex
	times []time.Time
	index int
}

func NewFixedClock(t time.Time) func() time.Time {
	return func() time.Time {
		return t
	}
}

func NewSequentialClock(times ...time.Time) func() time.Time {
	c := &Clock{times: times}
	return c.Now
}

func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.index >= len(c.times) {
		return c.times[len(c.times)-1]
	}

	t := c.times[c.index]
	c.index++
	return t
}

func AssertEventCount(t *testing.T, coll *mongo.Collection, expected int) {
	t.Helper()
	ctx := context.Background()
	count, err := coll.CountDocuments(ctx, bson.D{})
	require.NoError(t, err)
	require.Equal(t, int64(expected), count)
}

func AssertActiveEventCount(t *testing.T, coll *mongo.Collection, eventType string, expected int) {
	t.Helper()
	ctx := context.Background()
	filter := bson.D{
		{Key: "type", Value: eventType},
		{Key: "state", Value: domain.EventStateStarted},
	}
	count, err := coll.CountDocuments(ctx, filter)
	require.NoError(t, err)
	require.Equal(t, int64(expected), count)
}
