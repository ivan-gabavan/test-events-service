package app_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mongodb"

	"events-service/internal/app"
	"events-service/internal/config"
)

func TestNew_Success(t *testing.T) {
	if os.Getenv("SKIP_INTEGRATION") != "" {
		t.Skip("Skipping integration test")
	}

	ctx := context.Background()
	logger := zerolog.New(os.Stdout)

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

	cfg := &config.Config{
		HTTPPort:         8080,
		MongoURI:         mongoURI,
		MongoDatabase:    "test_events_app",
		MongoCollection:  "events",
		WorkerBufferSize: 128,
		WorkerCount:      32,
	}

	application, err := app.New(ctx, cfg, logger)
	require.NoError(t, err)
	require.NotNil(t, application)
	require.NotNil(t, application.Server)
	require.NotNil(t, application.Repository)
	require.NotNil(t, application.Workers)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	application.Shutdown(shutdownCtx, logger)
}

func TestNew_InvalidMongoURI(t *testing.T) {
	ctx := context.Background()
	logger := zerolog.New(os.Stdout)

	cfg := &config.Config{
		HTTPPort:         8080,
		MongoURI:         "invalid://uri",
		MongoDatabase:    "test_db",
		MongoCollection:  "events",
		WorkerBufferSize: 128,
		WorkerCount:      32,
	}

	application, err := app.New(ctx, cfg, logger)
	require.Error(t, err)
	require.Nil(t, application)
	require.Contains(t, err.Error(), "mongo")
}

func TestApplication_Shutdown(t *testing.T) {
	if os.Getenv("SKIP_INTEGRATION") != "" {
		t.Skip("Skipping integration test")
	}

	ctx := context.Background()
	logger := zerolog.New(os.Stdout)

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

	cfg := &config.Config{
		HTTPPort:         8080,
		MongoURI:         mongoURI,
		MongoDatabase:    "test_events_shutdown",
		MongoCollection:  "events",
		WorkerBufferSize: 128,
		WorkerCount:      32,
	}

	application, err := app.New(ctx, cfg, logger)
	require.NoError(t, err)
	require.NotNil(t, application)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	application.Shutdown(shutdownCtx, logger)

	application.Shutdown(shutdownCtx, logger)
}

func TestNew_WithCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	logger := zerolog.New(os.Stdout)

	cfg := &config.Config{
		HTTPPort:         8080,
		MongoURI:         "mongodb://localhost:27017",
		MongoDatabase:    "test_db",
		MongoCollection:  "events",
		WorkerBufferSize: 128,
		WorkerCount:      32,
	}

	application, err := app.New(ctx, cfg, logger)
	require.Error(t, err)
	require.Nil(t, application)
}
