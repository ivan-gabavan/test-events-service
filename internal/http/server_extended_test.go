package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"events-service/internal/domain"
	httpapi "events-service/internal/http"
	"events-service/internal/http/openapi"
	"events-service/internal/http/validation"
	"events-service/internal/service"
	"events-service/internal/worker"
)

func TestValidation_EventType(t *testing.T) {
	tests := []struct {
		name       string
		eventType  string
		wantStatus int
		wantCode   string
	}{
		{
			name:       "valid lowercase",
			eventType:  "deployment",
			wantStatus: http.StatusOK,
		},
		{
			name:       "valid with numbers",
			eventType:  "deploy123",
			wantStatus: http.StatusOK,
		},
		{
			name:       "invalid uppercase",
			eventType:  "Deploy",
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_FAILED",
		},
		{
			name:       "invalid special chars",
			eventType:  "deploy-test",
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_FAILED",
		},
		{
			name:       "invalid spaces",
			eventType:  "deploy test",
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_FAILED",
		},
		{
			name:       "empty type",
			eventType:  "",
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_FAILED",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mockTestRepo{}
			h := setupTestHandler(t, repo)

			body := fmt.Sprintf(`{"type":"%s"}`, tt.eventType)
			req := httptest.NewRequest(http.MethodPost, "/v1/start", bytes.NewBufferString(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.ServeHTTP(w, req)

			require.Equal(t, tt.wantStatus, w.Code)
			if tt.wantCode != "" {
				var resp openapi.Error
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
				require.NotNil(t, resp.Message)
				require.Equal(t, tt.wantCode, *resp.Message)
			}
		})
	}
}

func TestQueryParameters_Validation(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantStatus int
		wantCode   string
	}{
		{
			name:       "valid offset",
			query:      "offset=10",
			wantStatus: http.StatusOK,
		},
		{
			name:       "valid limit",
			query:      "limit=50",
			wantStatus: http.StatusOK,
		},
		{
			name:       "valid offset and limit",
			query:      "offset=10&limit=50",
			wantStatus: http.StatusOK,
		},
		{
			name:       "valid type filter",
			query:      "type=deploy",
			wantStatus: http.StatusOK,
		},
		{
			name:       "negative offset",
			query:      "offset=-1",
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_FAILED",
		},
		{
			name:       "negative limit",
			query:      "limit=-1",
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_FAILED",
		},
		{
			name:       "limit over 100",
			query:      "limit=101",
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_FAILED",
		},
		{
			name:       "non-numeric offset",
			query:      "offset=abc",
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_QUERY",
		},
		{
			name:       "invalid type",
			query:      "type=DEPLOY",
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_FAILED",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mockTestRepo{}
			h := setupTestHandler(t, repo)

			req := httptest.NewRequest(http.MethodGet, "/v1?"+tt.query, nil)
			w := httptest.NewRecorder()

			h.ServeHTTP(w, req)

			require.Equal(t, tt.wantStatus, w.Code)
			if tt.wantCode != "" {
				var resp openapi.Error
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
				require.NotNil(t, resp.Message)
				require.Equal(t, tt.wantCode, *resp.Message)
			}
		})
	}
}

func TestJSONParsing_EdgeCases(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{
			name:       "valid json",
			body:       `{"type":"test"}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "empty body",
			body:       "",
			wantStatus: http.StatusBadRequest,
			wantCode:   "REQUEST_BODY_EMPTY",
		},
		{
			name:       "invalid json syntax",
			body:       `{"type":}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_JSON",
		},
		{
			name:       "unclosed json",
			body:       `{"type":"test"`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_JSON",
		},
		{
			name:       "trailing data",
			body:       `{"type":"test"}{"extra":"data"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "UNEXPECTED_TRAILING_DATA",
		},
		{
			name:       "unknown fields",
			body:       `{"type":"test","unknown":"field"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_REQUEST",
		},
		{
			name:       "null type",
			body:       `{"type":null}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_FAILED",
		},
		{
			name:       "array instead of object",
			body:       `[{"type":"test"}]`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_REQUEST",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &mockTestRepo{}
			h := setupTestHandler(t, repo)

			var req *http.Request
			if tt.body == "" {
				req = httptest.NewRequest(http.MethodPost, "/v1/start", nil)
			} else {
				req = httptest.NewRequest(http.MethodPost, "/v1/start", bytes.NewBufferString(tt.body))
			}
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.ServeHTTP(w, req)

			require.Equal(t, tt.wantStatus, w.Code)
			if tt.wantCode != "" {
				var resp openapi.Error
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
				require.NotNil(t, resp.Message)
				require.Equal(t, tt.wantCode, *resp.Message)
			}
		})
	}
}

func TestGetV1_SuccessResponse(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	finishedAt := now.Add(time.Hour)

	events := []domain.Event{
		{
			ID:        "1",
			Type:      "deploy",
			State:     domain.EventStateStarted,
			StartedAt: now,
		},
		{
			ID:         "2",
			Type:       "build",
			State:      domain.EventStateFinished,
			StartedAt:  now.Add(-time.Hour),
			FinishedAt: &finishedAt,
		},
	}

	repo := &mockTestRepo{
		listEventsFunc: func(ctx context.Context, filter domain.ListFilter) ([]domain.Event, error) {
			return events, nil
		},
	}

	h := setupTestHandler(t, repo)

	req := httptest.NewRequest(http.MethodGet, "/v1", nil)
	w := httptest.NewRecorder()

	h.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)

	var resp openapi.EventsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp, 2)

	require.Equal(t, "deploy", resp[0].Type)
	require.Equal(t, "started", string(resp[0].State))
	require.Nil(t, resp[0].FinishedAt)

	require.Equal(t, "build", resp[1].Type)
	require.Equal(t, "finished", string(resp[1].State))
	require.NotNil(t, resp[1].FinishedAt)
}

type mockTestRepo struct {
	listEventsFunc       func(ctx context.Context, filter domain.ListFilter) ([]domain.Event, error)
	findActiveByTypeFunc func(ctx context.Context, eventType string) (*domain.Event, error)
	insertEventFunc      func(ctx context.Context, event *domain.Event) error
	finishEventFunc      func(ctx context.Context, eventType string, finishedAt time.Time) (*domain.Event, error)
}

func (m *mockTestRepo) ListEvents(ctx context.Context, filter domain.ListFilter) ([]domain.Event, error) {
	if m.listEventsFunc != nil {
		return m.listEventsFunc(ctx, filter)
	}
	return []domain.Event{}, nil
}

func (m *mockTestRepo) FindActiveByType(ctx context.Context, eventType string) (*domain.Event, error) {
	if m.findActiveByTypeFunc != nil {
		return m.findActiveByTypeFunc(ctx, eventType)
	}
	return nil, domain.ErrNotFound
}

func (m *mockTestRepo) InsertEvent(ctx context.Context, event *domain.Event) error {
	if m.insertEventFunc != nil {
		return m.insertEventFunc(ctx, event)
	}
	event.ID = "test-id"
	return nil
}

func (m *mockTestRepo) FinishEvent(ctx context.Context, eventType string, finishedAt time.Time) (*domain.Event, error) {
	if m.finishEventFunc != nil {
		return m.finishEventFunc(ctx, eventType, finishedAt)
	}
	return &domain.Event{
		ID:         "test-id",
		Type:       eventType,
		State:      domain.EventStateFinished,
		StartedAt:  finishedAt.Add(-time.Hour),
		FinishedAt: &finishedAt,
	}, nil
}

func (m *mockTestRepo) Ping(ctx context.Context) error  { return nil }
func (m *mockTestRepo) Close(ctx context.Context) error { return nil }

func setupTestHandler(t *testing.T, repo domain.EventRepository) http.Handler {
	t.Helper()
	v, err := validation.NewValidator()
	require.NoError(t, err)
	svc := service.New(repo, worker.NewManager(8, 2), 100)
	srv := httpapi.NewServer(svc, zerolog.Nop(), v)
	return srv.Router()
}
