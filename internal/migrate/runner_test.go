package migrate_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mongodb"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"events-service/internal/migrate"
)

func TestUp_Success(t *testing.T) {
	if os.Getenv("SKIP_INTEGRATION") != "" {
		t.Skip("Skipping integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	mongoContainer, err := mongodb.RunContainer(ctx,
		testcontainers.WithImage("mongo:7"),
	)
	require.NoError(t, err)
	defer func() {
		if err := mongoContainer.Terminate(ctx); err != nil {
			t.Logf("failed to terminate container: %s", err)
		}
	}()

	mongoURI, err := mongoContainer.ConnectionString(ctx)
	require.NoError(t, err)

	client, err := mongo.Connect(ctx, options.Client().ApplyURI(mongoURI))
	require.NoError(t, err)
	defer client.Disconnect(context.Background())

	dbName := "test_migrations_" + time.Now().Format("20060102150405")
	db := client.Database(dbName)
	defer func() {
		_ = db.Drop(context.Background())
	}()

	err = migrate.Up(ctx, db)
	require.NoError(t, err)

	collections, err := db.ListCollectionNames(ctx, bson.M{})
	require.NoError(t, err)
	require.Contains(t, collections, "schema_migrations")
}

func TestUp_AlreadyMigrated(t *testing.T) {
	if os.Getenv("SKIP_INTEGRATION") != "" {
		t.Skip("Skipping integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	mongoContainer, err := mongodb.RunContainer(ctx,
		testcontainers.WithImage("mongo:7"),
	)
	require.NoError(t, err)
	defer func() {
		if err := mongoContainer.Terminate(ctx); err != nil {
			t.Logf("failed to terminate container: %s", err)
		}
	}()

	mongoURI, err := mongoContainer.ConnectionString(ctx)
	require.NoError(t, err)

	client, err := mongo.Connect(ctx, options.Client().ApplyURI(mongoURI))
	require.NoError(t, err)
	defer client.Disconnect(context.Background())

	dbName := "test_migrations_double_" + time.Now().Format("20060102150405")
	db := client.Database(dbName)
	defer func() {
		_ = db.Drop(context.Background())
	}()

	err = migrate.Up(ctx, db)
	require.NoError(t, err)

	err = migrate.Up(ctx, db)
	require.NoError(t, err)
}

func TestUp_WithCanceledContext(t *testing.T) {
	if os.Getenv("SKIP_INTEGRATION") != "" {
		t.Skip("Skipping integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	mongoContainer, err := mongodb.RunContainer(ctx,
		testcontainers.WithImage("mongo:7"),
	)
	require.NoError(t, err)
	defer func() {
		if err := mongoContainer.Terminate(ctx); err != nil {
			t.Logf("failed to terminate container: %s", err)
		}
	}()

	mongoURI, err := mongoContainer.ConnectionString(ctx)
	require.NoError(t, err)

	client, err := mongo.Connect(ctx, options.Client().ApplyURI(mongoURI))
	require.NoError(t, err)
	defer client.Disconnect(context.Background())

	dbName := "test_migrations_cancel_" + time.Now().Format("20060102150405")
	db := client.Database(dbName)
	defer func() {
		_ = db.Drop(context.Background())
	}()

	canceledCtx, cancelFunc := context.WithCancel(context.Background())
	cancelFunc()

	err = migrate.Up(canceledCtx, db)
	require.NoError(t, err)
}