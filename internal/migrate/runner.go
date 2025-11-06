package migrate

import (
	"context"
	"fmt"

	gomigrate "github.com/golang-migrate/migrate/v4"
	mgmigrate "github.com/golang-migrate/migrate/v4/database/mongodb"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"go.mongodb.org/mongo-driver/mongo"

	"events-service/migrations"
)

func Up(ctx context.Context, db *mongo.Database) error {
	driver, err := mgmigrate.WithInstance(db.Client(), &mgmigrate.Config{
		DatabaseName: db.Name(),
	})
	if err != nil {
		return fmt.Errorf("mongo driver: %w", err)
	}
	src, err := iofs.New(migrations.Files, ".")
	if err != nil {
		return fmt.Errorf("iofs source: %w", err)
	}
	m, err := gomigrate.NewWithInstance("iofs", src, db.Name(), driver)
	if err != nil {
		return fmt.Errorf("migrate init: %w", err)
	}
	if err := m.Up(); err != nil && err != gomigrate.ErrNoChange {
		return fmt.Errorf("migrate up: %w", err)
	}
	return nil
}
