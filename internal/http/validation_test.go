package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	httpapi "events-service/internal/http"
	"events-service/internal/http/validation"
	"events-service/internal/service"
	"events-service/internal/testutil"
	"events-service/internal/worker"
)

func TestValidation_EmptyEventType(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	logger := zerolog.Nop()
	workers := worker.NewManager(32, 16)
	defer workers.Close()

	svc := service.New(db.Repository, workers, 100)
	validator, _ := validation.NewValidator()
	httpServer := httpapi.NewServer(svc, logger, validator)

	req := map[string]string{
		"type": "",
	}
	body, _ := json.Marshal(req)

	r := httptest.NewRequest(http.MethodPost, "/v1/start", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	httpServer.Router().ServeHTTP(w, r)

	require.Equal(t, http.StatusBadRequest, w.Code)
}

func TestValidation_SpecialCharactersInType(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	logger := zerolog.Nop()
	workers := worker.NewManager(32, 16)
	defer workers.Close()

	svc := service.New(db.Repository, workers, 100)
	validator, _ := validation.NewValidator()
	httpServer := httpapi.NewServer(svc, logger, validator)

	invalidTypes := []string{
		"type/with/slash",
		"type\\with\\backslash",
		"type with spaces",
		"type\nwith\nnewlines",
		"type\twith\ttabs",
		"кириллица",
		"TYPE_UPPER",
		"type-with-dash",
		"type.with.dot",
	}

	for _, eventType := range invalidTypes {
		req := map[string]string{
			"type": eventType,
		}
		body, _ := json.Marshal(req)

		r := httptest.NewRequest(http.MethodPost, "/v1/start", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		httpServer.Router().ServeHTTP(w, r)

		require.Equal(t, http.StatusBadRequest, w.Code, "Type: %s should be rejected", eventType)
	}

	validTypes := []string{
		"deployment",
		"build123",
		"test01",
		"release",
		"migration2024",
		"a1b2c3",
	}

	for _, eventType := range validTypes {
		req := map[string]string{
			"type": eventType,
		}
		body, _ := json.Marshal(req)

		r := httptest.NewRequest(http.MethodPost, "/v1/start", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		httpServer.Router().ServeHTTP(w, r)

		require.Equal(t, http.StatusOK, w.Code, "Type: %s should be accepted", eventType)
	}
}

func TestValidation_VeryLongEventType(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	logger := zerolog.Nop()
	workers := worker.NewManager(32, 16)
	defer workers.Close()

	svc := service.New(db.Repository, workers, 100)
	validator, _ := validation.NewValidator()
	httpServer := httpapi.NewServer(svc, logger, validator)

	longType := strings.Repeat("a", 10000)
	req := map[string]string{
		"type": longType,
	}
	body, _ := json.Marshal(req)

	r := httptest.NewRequest(http.MethodPost, "/v1/start", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	httpServer.Router().ServeHTTP(w, r)

	require.Equal(t, http.StatusOK, w.Code, "Very long type should still be accepted if valid characters")
}

func TestValidation_NegativePagination(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	logger := zerolog.Nop()
	workers := worker.NewManager(32, 16)
	defer workers.Close()

	svc := service.New(db.Repository, workers, 100)
	validator, _ := validation.NewValidator()
	httpServer := httpapi.NewServer(svc, logger, validator)

	tests := []struct {
		name       string
		query      string
		expectCode int
	}{
		{"Negative offset", "?offset=-1", http.StatusBadRequest},
		{"Negative limit", "?limit=-10", http.StatusBadRequest},
		{"Zero limit", "?limit=0", http.StatusOK},
		{"Huge limit", "?limit=1000000", http.StatusBadRequest},
		{"Limit over 100", "?limit=101", http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/v1"+tt.query, nil)
			w := httptest.NewRecorder()

			httpServer.Router().ServeHTTP(w, r)

			require.Equal(t, tt.expectCode, w.Code)
		})
	}
}

func TestValidation_InvalidJSON(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer db.Cleanup()

	logger := zerolog.Nop()
	workers := worker.NewManager(32, 16)
	defer workers.Close()

	svc := service.New(db.Repository, workers, 100)
	validator, _ := validation.NewValidator()
	httpServer := httpapi.NewServer(svc, logger, validator)

	invalidJSONs := []string{
		`{"type":}`,
		`{"type": null}`,
		`{"typ": "test"}`,
		`{type: "test"}`,
		`["not", "an", "object"]`,
		`"just a string"`,
		``,
	}

	for _, invalidJSON := range invalidJSONs {
		r := httptest.NewRequest(http.MethodPost, "/v1/start", strings.NewReader(invalidJSON))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		httpServer.Router().ServeHTTP(w, r)

		require.Equal(t, http.StatusBadRequest, w.Code, "Invalid JSON: %s", invalidJSON)
	}
}
