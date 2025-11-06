package config

import (
	"fmt"
	"os"

	"github.com/ilyakaznacheev/cleanenv"
)

// Config holds all configuration parameters for the application
type Config struct {
	HTTPPort int    `env:"PORT" env-default:"8080" yaml:"PORT"`
	MongoURI string `env:"MONGO_URI" env-required:"true" yaml:"MONGO_URI"`

	MongoDatabase   string `env:"MONGO_DB" env-required:"true" yaml:"MONGO_DB"`
	MongoCollection string `env:"MONGO_COLLECTION" env-default:"events" yaml:"MONGO_COLLECTION"`

	WorkerBufferSize int `env:"WORKER_BUFFER_SIZE" env-default:"128" yaml:"WORKER_BUFFER_SIZE"`
	WorkerCount      int `env:"WORKER_COUNT" env-default:"32" yaml:"WORKER_COUNT"`

	MaxListLimit int64 `env:"MAX_LIST_LIMIT" env-default:"100" yaml:"MAX_LIST_LIMIT"`
}

// Load reads configuration from environment variables or a config file
func Load() (*Config, error) {
	var cfg Config

	if path, ok := os.LookupEnv("CONFIG_PATH"); ok && path != "" {
		if err := cleanenv.ReadConfig(path, &cfg); err != nil {
			return nil, fmt.Errorf("load config file: %w", err)
		}
	} else {
		if err := cleanenv.ReadEnv(&cfg); err != nil {
			return nil, fmt.Errorf("load config: %w", err)
		}
	}

	return &cfg, nil
}
