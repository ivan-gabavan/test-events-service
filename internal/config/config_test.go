package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"events-service/internal/config"
)

func TestLoad_FromEnv(t *testing.T) {
	originalEnv := map[string]string{
		"PORT":               os.Getenv("PORT"),
		"MONGO_URI":          os.Getenv("MONGO_URI"),
		"MONGO_DB":           os.Getenv("MONGO_DB"),
		"MONGO_COLLECTION":   os.Getenv("MONGO_COLLECTION"),
		"WORKER_BUFFER_SIZE": os.Getenv("WORKER_BUFFER_SIZE"),
		"WORKER_COUNT":       os.Getenv("WORKER_COUNT"),
		"CONFIG_PATH":        os.Getenv("CONFIG_PATH"),
	}
	defer func() {
		for k, v := range originalEnv {
			if v == "" {
				os.Unsetenv(k)
			} else {
				os.Setenv(k, v)
			}
		}
	}()

	os.Unsetenv("CONFIG_PATH")
	os.Setenv("PORT", "9090")
	os.Setenv("MONGO_URI", "mongodb://test:27017")
	os.Setenv("MONGO_DB", "test_db")
	os.Setenv("MONGO_COLLECTION", "test_events")
	os.Setenv("WORKER_BUFFER_SIZE", "256")
	os.Setenv("WORKER_COUNT", "64")

	cfg, err := config.Load()
	require.NoError(t, err)
	require.NotNil(t, cfg)

	require.Equal(t, 9090, cfg.HTTPPort)
	require.Equal(t, "mongodb://test:27017", cfg.MongoURI)
	require.Equal(t, "test_db", cfg.MongoDatabase)
	require.Equal(t, "test_events", cfg.MongoCollection)
	require.Equal(t, 256, cfg.WorkerBufferSize)
	require.Equal(t, 64, cfg.WorkerCount)
}

func TestLoad_DefaultValues(t *testing.T) {
	originalEnv := map[string]string{
		"PORT":               os.Getenv("PORT"),
		"MONGO_URI":          os.Getenv("MONGO_URI"),
		"MONGO_DB":           os.Getenv("MONGO_DB"),
		"MONGO_COLLECTION":   os.Getenv("MONGO_COLLECTION"),
		"WORKER_BUFFER_SIZE": os.Getenv("WORKER_BUFFER_SIZE"),
		"WORKER_COUNT":       os.Getenv("WORKER_COUNT"),
		"CONFIG_PATH":        os.Getenv("CONFIG_PATH"),
	}
	defer func() {
		for k, v := range originalEnv {
			if v == "" {
				os.Unsetenv(k)
			} else {
				os.Setenv(k, v)
			}
		}
	}()

	os.Unsetenv("CONFIG_PATH")
	os.Unsetenv("PORT")
	os.Unsetenv("MONGO_COLLECTION")
	os.Unsetenv("WORKER_BUFFER_SIZE")
	os.Unsetenv("WORKER_COUNT")
	os.Setenv("MONGO_URI", "mongodb://localhost:27017")
	os.Setenv("MONGO_DB", "events_db")

	cfg, err := config.Load()
	require.NoError(t, err)
	require.NotNil(t, cfg)

	require.Equal(t, 8080, cfg.HTTPPort)
	require.Equal(t, "events", cfg.MongoCollection)
	require.Equal(t, 128, cfg.WorkerBufferSize)
	require.Equal(t, 32, cfg.WorkerCount)
}

func TestLoad_MissingRequiredEnv(t *testing.T) {
	originalEnv := map[string]string{
		"MONGO_URI":   os.Getenv("MONGO_URI"),
		"MONGO_DB":    os.Getenv("MONGO_DB"),
		"CONFIG_PATH": os.Getenv("CONFIG_PATH"),
	}
	defer func() {
		for k, v := range originalEnv {
			if v == "" {
				os.Unsetenv(k)
			} else {
				os.Setenv(k, v)
			}
		}
	}()

	os.Unsetenv("CONFIG_PATH")
	os.Unsetenv("MONGO_URI")
	os.Setenv("MONGO_DB", "test_db")

	cfg, err := config.Load()
	require.Error(t, err)
	require.Nil(t, cfg)
	require.Contains(t, err.Error(), "load config")
}

func TestLoad_FromFile(t *testing.T) {
	originalConfigPath := os.Getenv("CONFIG_PATH")
	defer func() {
		if originalConfigPath == "" {
			os.Unsetenv("CONFIG_PATH")
		} else {
			os.Setenv("CONFIG_PATH", originalConfigPath)
		}
	}()

	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "config.yaml")
	configContent := `
PORT: 3000
MONGO_URI: mongodb://file:27017
MONGO_DB: file_db
MONGO_COLLECTION: file_events
WORKER_BUFFER_SIZE: 512
WORKER_COUNT: 16
`
	err := os.WriteFile(configFile, []byte(configContent), 0644)
	require.NoError(t, err)

	os.Setenv("CONFIG_PATH", configFile)

	cfg, err := config.Load()
	require.NoError(t, err)
	require.NotNil(t, cfg)

	require.Equal(t, 3000, cfg.HTTPPort)
	require.Equal(t, "mongodb://file:27017", cfg.MongoURI)
	require.Equal(t, "file_db", cfg.MongoDatabase)
	require.Equal(t, "file_events", cfg.MongoCollection)
	require.Equal(t, 512, cfg.WorkerBufferSize)
	require.Equal(t, 16, cfg.WorkerCount)
}

func TestLoad_InvalidConfigFile(t *testing.T) {
	originalConfigPath := os.Getenv("CONFIG_PATH")
	defer func() {
		if originalConfigPath == "" {
			os.Unsetenv("CONFIG_PATH")
		} else {
			os.Setenv("CONFIG_PATH", originalConfigPath)
		}
	}()

	os.Setenv("CONFIG_PATH", "/non/existent/file.yaml")

	cfg, err := config.Load()
	require.Error(t, err)
	require.Nil(t, cfg)
	require.Contains(t, err.Error(), "load config file")
}
