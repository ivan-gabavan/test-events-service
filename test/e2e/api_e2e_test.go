package e2e_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	httpapi "events-service/internal/http"
	"events-service/internal/http/openapi"
	"events-service/internal/http/validation"
	"events-service/internal/service"
	"events-service/internal/testutil"
	"events-service/internal/worker"
)

func TestE2E_CompleteEventLifecycle(t *testing.T) {
	server, cleanup := setupE2EServer(t)
	defer cleanup()

	eventType := "deployment"

	resp := startEvent(t, server, eventType)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	events := listEvents(t, server, eventType)
	require.Len(t, events, 1)
	require.Equal(t, eventType, events[0].Type)
	require.Equal(t, "started", string(events[0].State))
	require.Nil(t, events[0].FinishedAt)

	resp = finishEvent(t, server, eventType)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	events = listEvents(t, server, eventType)
	require.Len(t, events, 1)
	require.Equal(t, "finished", string(events[0].State))
	require.NotNil(t, events[0].FinishedAt)

	resp = finishEvent(t, server, eventType)
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestE2E_ConcurrentStartRequests(t *testing.T) {
	server, cleanup := setupE2EServer(t)
	defer cleanup()

	eventType := "build"
	const concurrentRequests = 10

	var wg sync.WaitGroup
	wg.Add(concurrentRequests)

	responses := make([]int, 0, concurrentRequests)
	var mu sync.Mutex

	for i := 0; i < concurrentRequests; i++ {
		go func() {
			defer wg.Done()
			resp := startEvent(t, server, eventType)
			mu.Lock()
			responses = append(responses, resp.StatusCode)
			mu.Unlock()
			resp.Body.Close()
		}()
	}

	wg.Wait()

	for i, status := range responses {
		require.Equal(t, http.StatusOK, status, "Request %d failed", i)
	}

	events := listEvents(t, server, eventType)
	require.Len(t, events, 1, "Expected exactly one event in database")
}

func TestE2E_MultipleEventTypes(t *testing.T) {
	server, cleanup := setupE2EServer(t)
	defer cleanup()

	eventTypes := []string{"deploy", "build", "test", "release"}

	for _, eventType := range eventTypes {
		resp := startEvent(t, server, eventType)
		require.Equal(t, http.StatusOK, resp.StatusCode)
	}

	allEvents := listEvents(t, server, "")
	require.Len(t, allEvents, len(eventTypes))

	for _, eventType := range eventTypes {
		resp := finishEvent(t, server, eventType)
		require.Equal(t, http.StatusOK, resp.StatusCode)
	}

	allEvents = listEvents(t, server, "")
	require.Len(t, allEvents, len(eventTypes))
	for _, event := range allEvents {
		require.Equal(t, "finished", string(event.State))
	}
}

func TestE2E_Pagination(t *testing.T) {
	server, cleanup := setupE2EServer(t)
	defer cleanup()

	for i := 0; i < 10; i++ {
		eventType := fmt.Sprintf("event%d", i)
		resp := startEvent(t, server, eventType)
		require.Equal(t, http.StatusOK, resp.StatusCode)
	}

	page1 := listEventsWithParams(t, server, "?limit=5")
	require.Len(t, page1, 5)

	page2 := listEventsWithParams(t, server, "?offset=5&limit=5")
	require.Len(t, page2, 5)

	for i, event := range page1 {
		require.NotEqual(t, page2[i].Type, event.Type)
	}
}

func setupE2EServer(t *testing.T) (*httptest.Server, func()) {
	t.Helper()

	db := testutil.SetupTestDB(t)

	workers := worker.NewManager(32, 8)
	svc := service.New(db.Repository, workers, 100)
	validate, err := validation.NewValidator()
	require.NoError(t, err)

	logger := zerolog.Nop()
	httpServer := httpapi.NewServer(svc, logger, validate)
	server := httptest.NewServer(httpServer.Router())

	cleanup := func() {
		server.Close()
		workers.Close()
		db.Cleanup()
	}

	return server, cleanup
}

func startEvent(t *testing.T, server *httptest.Server, eventType string) *http.Response {
	t.Helper()
	body := fmt.Sprintf(`{"type":"%s"}`, eventType)
	resp, err := http.Post(
		server.URL+"/v1/start",
		"application/json",
		bytes.NewBufferString(body),
	)
	require.NoError(t, err)
	return resp
}

func finishEvent(t *testing.T, server *httptest.Server, eventType string) *http.Response {
	t.Helper()
	body := fmt.Sprintf(`{"type":"%s"}`, eventType)
	resp, err := http.Post(
		server.URL+"/v1/finish",
		"application/json",
		bytes.NewBufferString(body),
	)
	require.NoError(t, err)
	return resp
}

func listEvents(t *testing.T, server *httptest.Server, eventType string) openapi.EventsResponse {
	t.Helper()
	url := server.URL + "/v1"
	if eventType != "" {
		url += "?type=" + eventType
	}
	return listEventsWithURL(t, url)
}

func listEventsWithParams(t *testing.T, server *httptest.Server, params string) openapi.EventsResponse {
	t.Helper()
	return listEventsWithURL(t, server.URL+"/v1"+params)
}

func listEventsWithURL(t *testing.T, url string) openapi.EventsResponse {
	t.Helper()
	resp, err := http.Get(url)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	defer resp.Body.Close()

	var events openapi.EventsResponse
	err = json.Unmarshal(body, &events)
	require.NoError(t, err)

	return events
}
