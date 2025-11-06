package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"events-service/internal/config"
	"events-service/internal/domain"
	httpapi "events-service/internal/http"
	"events-service/internal/http/validation"
	dbmigrate "events-service/internal/migrate"
	"events-service/internal/repository"
	"events-service/internal/service"
	"events-service/internal/worker"
)

// Application represents the main application structure containing all core components
type Application struct {
	Server     *http.Server           // HTTP server instance
	Repository domain.EventRepository // Event repository for data persistence
	Workers    *worker.Manager        // Worker pool manager for concurrent operations

	shutdownOnce sync.Once // Ensures shutdown is performed only once
}

// New creates and initializes a new Application instance with all required dependencies
func New(ctx context.Context, cfg *config.Config, logger zerolog.Logger) (*Application, error) {
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(cfg.MongoURI))
	if err != nil {
		return nil, fmt.Errorf("connect mongo: %w", err)
	}

	db := client.Database(cfg.MongoDatabase)
	if err := dbmigrate.Up(ctx, db); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	collection := db.Collection(cfg.MongoCollection)
	repo := repository.NewMongoRepository(collection)

	cleanupRepo := func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := repo.Close(closeCtx); err != nil {
			logger.Error().Err(err).Msg("mongo disconnect during setup")
		}
	}

	if err := repo.Ping(ctx); err != nil {
		cleanupRepo()
		return nil, fmt.Errorf("mongo ping: %w", err)
	}

	validate, err := validation.NewValidator()
	if err != nil {
		cleanupRepo()
		return nil, fmt.Errorf("setup validator: %w", err)
	}

	workers := worker.NewManager(cfg.WorkerBufferSize, cfg.WorkerCount)
	svc := service.New(repo, workers, cfg.MaxListLimit)
	httpServer := httpapi.NewServer(svc, logger, validate)

	server := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.HTTPPort),
		Handler: httpServer.Router(),
	}

	return &Application{
		Server:     server,
		Repository: repo,
		Workers:    workers,
	}, nil
}

// Shutdown gracefully shuts down the application, closing all resources properly
func (a *Application) Shutdown(ctx context.Context, logger zerolog.Logger) {
	a.shutdownOnce.Do(func() {
		shutdownCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()

		if err := a.Server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error().Err(err).Msg("server shutdown failed")
		}

		if err := a.Workers.Close(); err != nil {
			logger.Error().Err(err).Msg("workers close failed")
		}

		repoCtx, repoCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer repoCancel()
		if err := a.Repository.Close(repoCtx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error().Err(err).Msg("repository close failed")
		}
	})
}
