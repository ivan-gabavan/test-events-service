package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"events-service/internal/domain"
	httpapi "events-service/internal/http"
	"events-service/internal/http/openapi"
	"events-service/internal/http/validation"
	"events-service/internal/service"
	"events-service/internal/worker"
)

type fakeRepo struct {
	listErr   error
	finishErr error
}

func (f *fakeRepo) ListEvents(ctx context.Context, filter domain.ListFilter) ([]domain.Event, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return nil, nil
}

func (f *fakeRepo) FindActiveByType(ctx context.Context, eventType string) (*domain.Event, error) {
	return nil, domain.ErrNotFound
}

func (f *fakeRepo) InsertEvent(ctx context.Context, event *domain.Event) error { return nil }

func (f *fakeRepo) FinishEvent(ctx context.Context, eventType string, finishedAt time.Time) (*domain.Event, error) {
	if f.finishErr != nil {
		return nil, f.finishErr
	}
	return &domain.Event{Type: eventType, State: domain.EventStateFinished, StartedAt: finishedAt}, nil
}

func (f *fakeRepo) Ping(ctx context.Context) error  { return nil }
func (f *fakeRepo) Close(ctx context.Context) error { return nil }

// helper to build a test server handler with provided repo behavior
func newTestHandler(t *testing.T, repo domain.EventRepository) http.Handler {
	t.Helper()
	v, err := validation.NewValidator()
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(repo, worker.NewManager(8, 2), 100)
	srv := httpapi.NewServer(svc, zerolog.Nop(), v)
	return srv.Router()
}

func decodeErrorBody(t *testing.T, body []byte) string {
	t.Helper()
	var e openapi.Error
	if err := json.Unmarshal(body, &e); err != nil {
		t.Fatalf("unmarshal error body: %v", err)
	}
	if e.Message == nil {
		t.Fatalf("no message field present")
	}
	return *e.Message
}

func TestPostStart_EmptyBody(t *testing.T) {
	h := newTestHandler(t, &fakeRepo{})
	req := httptest.NewRequest(http.MethodPost, "/v1/start", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", w.Code)
	}
	code := decodeErrorBody(t, w.Body.Bytes())
	if code != "REQUEST_BODY_EMPTY" {
		t.Fatalf("code=%s", code)
	}
}

func TestPostStart_InvalidJSON(t *testing.T) {
	h := newTestHandler(t, &fakeRepo{})
	req := httptest.NewRequest(http.MethodPost, "/v1/start", bytes.NewBufferString("{"))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", w.Code)
	}
	code := decodeErrorBody(t, w.Body.Bytes())
	if code != "INVALID_JSON" {
		t.Fatalf("code=%s", code)
	}
}

func TestPostStart_TrailingData(t *testing.T) {
	h := newTestHandler(t, &fakeRepo{})
	req := httptest.NewRequest(http.MethodPost, "/v1/start", bytes.NewBufferString(`{"type":"alpha"} {}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", w.Code)
	}
	code := decodeErrorBody(t, w.Body.Bytes())
	if code != "UNEXPECTED_TRAILING_DATA" {
		t.Fatalf("code=%s", code)
	}
}

func TestPostStart_ValidationFailed(t *testing.T) {
	h := newTestHandler(t, &fakeRepo{})
	req := httptest.NewRequest(http.MethodPost, "/v1/start", bytes.NewBufferString(`{"type":"ALPHA"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", w.Code)
	}
	code := decodeErrorBody(t, w.Body.Bytes())
	if code != "VALIDATION_FAILED" {
		t.Fatalf("code=%s", code)
	}
}

func TestGet_InvalidQuery(t *testing.T) {
	h := newTestHandler(t, &fakeRepo{})
	req := httptest.NewRequest(http.MethodGet, "/v1?offset=abc", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", w.Code)
	}
	code := decodeErrorBody(t, w.Body.Bytes())
	if code != "INVALID_QUERY" {
		t.Fatalf("code=%s", code)
	}
}

func TestFinishEvent_NotFound(t *testing.T) {
	h := newTestHandler(t, &fakeRepo{finishErr: domain.ErrNotFound})
	req := httptest.NewRequest(http.MethodPost, "/v1/finish", bytes.NewBufferString(`{"type":"alpha"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status=%d", w.Code)
	}
	code := decodeErrorBody(t, w.Body.Bytes())
	if code != "ACTIVE_EVENT_NOT_FOUND" {
		t.Fatalf("code=%s", code)
	}
}

func TestGet_InternalError(t *testing.T) {
	h := newTestHandler(t, &fakeRepo{listErr: errors.New("boom")})
	req := httptest.NewRequest(http.MethodGet, "/v1", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d", w.Code)
	}
	code := decodeErrorBody(t, w.Body.Bytes())
	if code != "INTERNAL_ERROR" {
		t.Fatalf("code=%s", code)
	}
}
