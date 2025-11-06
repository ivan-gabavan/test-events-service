package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-playground/validator/v10"
	"github.com/rs/zerolog"

	"events-service/internal/domain"
	"events-service/internal/http/dto"
	"events-service/internal/http/openapi"
	"events-service/internal/service"
)

// Server handles HTTP requests for the events service
type Server struct {
	service  *service.Service    // Business logic service
	logger   zerolog.Logger      // Structured logger
	validate *validator.Validate // Request validator
}

// NewServer creates a new HTTP server instance
func NewServer(service *service.Service, logger zerolog.Logger, validate *validator.Validate) *Server {
	return &Server{
		service:  service,
		logger:   logger,
		validate: validate,
	}
}

// Router creates and configures the HTTP router with all middleware
func (s *Server) Router() http.Handler {
	base := chi.NewRouter()
	base.Use(middleware.RequestID)
	base.Use(middleware.RealIP)
	base.Use(s.jsonRecoverer())
	base.Use(s.logRequests)

	return openapi.HandlerWithOptions(s, openapi.ChiServerOptions{
		BaseRouter: base,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			s.logger.Warn().Err(err).Msg("request validation failed")
			s.writeCode(w, http.StatusBadRequest, codeInvalidQuery)
		},
	})
}

func (s *Server) GetV1(w http.ResponseWriter, r *http.Request, params openapi.GetV1Params) {
	query := dto.ListEventsQuery{}
	if params.Type != nil {
		query.Type = *params.Type
	}
	if params.Offset != nil {
		offset := int64(*params.Offset)
		query.Offset = &offset
	}
	if params.Limit != nil {
		limit := int64(*params.Limit)
		query.Limit = &limit
	}

	if err := s.validate.Struct(query); err != nil {
		s.handleValidationError(w, err)
		return
	}

	filter := domain.ListFilter{
		Type: query.Type,
	}
	if query.Offset != nil {
		filter.Offset = *query.Offset
	}
	if query.Limit != nil {
		filter.Limit = *query.Limit
	}

	events, err := s.service.ListEvents(r.Context(), filter)
	if err != nil {
		s.logger.Error().Err(err).Msg("list events failed")
		s.writeCode(w, http.StatusInternalServerError, codeInternalError)
		return
	}

	resp := make(openapi.EventsResponse, 0, len(events))
	for _, evt := range events {
		resp = append(resp, struct {
			FinishedAt *time.Time                  `json:"finishedAt,omitempty"`
			StartedAt  time.Time                   `json:"startedAt"`
			State      openapi.EventsResponseState `json:"state"`
			Type       string                      `json:"type"`
		}{
			FinishedAt: evt.FinishedAt,
			StartedAt:  evt.StartedAt,
			State:      mapState(evt.State),
			Type:       evt.Type,
		})
	}

	s.writeJSON(w, http.StatusOK, resp)
}

func (s *Server) PostV1Start(w http.ResponseWriter, r *http.Request) {
	var req dto.StartEventRequest
	if err := decodeJSONBody(r, &req); err != nil {
		s.logger.Warn().Err(err).Msg("invalid request body")
		s.writeCode(w, http.StatusBadRequest, s.decodeErrorCode(err))
		return
	}

	if err := s.validate.Struct(req); err != nil {
		s.handleValidationError(w, err)
		return
	}

	_, err := s.service.StartEvent(r.Context(), req.Type)
	if err != nil {
		s.logger.Error().Err(err).Str("type", req.Type).Msg("start event failed")
		s.writeCode(w, http.StatusInternalServerError, codeInternalError)
		return
	}

	s.writeStatus(w, http.StatusOK)
}

func (s *Server) PostV1Finish(w http.ResponseWriter, r *http.Request) {
	var req dto.FinishEventRequest
	if err := decodeJSONBody(r, &req); err != nil {
		s.logger.Warn().Err(err).Msg("invalid request body")
		s.writeCode(w, http.StatusBadRequest, s.decodeErrorCode(err))
		return
	}

	if err := s.validate.Struct(req); err != nil {
		s.handleValidationError(w, err)
		return
	}

	_, err := s.service.FinishEvent(r.Context(), req.Type)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			s.writeCode(w, http.StatusNotFound, codeActiveEventNotFound)
			return
		}
		s.logger.Error().Err(err).Str("type", req.Type).Msg("finish event failed")
		s.writeCode(w, http.StatusInternalServerError, codeInternalError)
		return
	}

	s.writeStatus(w, http.StatusOK)
}

func (s *Server) handleValidationError(w http.ResponseWriter, err error) {
	var validationErrors validator.ValidationErrors
	if errors.As(err, &validationErrors) {
		s.logger.Warn().Err(err).Msg("payload validation failed")
		s.writeCode(w, http.StatusBadRequest, codeValidationFailed)
		return
	}
	s.writeCode(w, http.StatusBadRequest, codeInvalidRequest)
}

func decodeJSONBody[T any](r *http.Request, dest *T) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dest); err != nil {
		var syntaxErr *json.SyntaxError
		switch {
		case errors.As(err, &syntaxErr):
			return errInvalidJSON
		case errors.Is(err, io.EOF):
			return errBodyEmpty
		case errors.Is(err, io.ErrUnexpectedEOF):
			return errInvalidJSON
		default:
			return errInvalidRequest
		}
	}

	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errTrailingData
	}

	return nil
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if body == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		s.logger.Error().Err(err).Msg("write json failed")
	}
}

func (s *Server) writeStatus(w http.ResponseWriter, status int) {
	w.WriteHeader(status)
}

func (s *Server) writeCode(w http.ResponseWriter, status int, code ErrorCode) {
	msg := string(code)
	resp := openapi.Error{Message: &msg}
	s.writeJSON(w, status, resp)
}

var (
	errInvalidJSON    = errors.New("invalid_json")
	errBodyEmpty      = errors.New("request_body_empty")
	errTrailingData   = errors.New("unexpected_trailing_data")
	errInvalidRequest = errors.New("invalid_request")
)

func (s *Server) decodeErrorCode(err error) ErrorCode {
	switch {
	case errors.Is(err, errBodyEmpty):
		return codeRequestBodyEmpty
	case errors.Is(err, errInvalidJSON):
		return codeInvalidJSON
	case errors.Is(err, errTrailingData):
		return codeUnexpectedTrailingData
	default:
		return codeInvalidRequest
	}
}

func (s *Server) jsonRecoverer() func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					s.logger.Error().Interface("panic", rec).Msg("panic recovered")
					s.writeCode(w, http.StatusInternalServerError, codeInternalError)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

		next.ServeHTTP(ww, r)

		s.logger.Info().
			Str("method", r.Method).
			Str("path", r.URL.Path).
			Int("status", ww.Status()).
			Int("bytes", ww.BytesWritten()).
			Dur("duration", time.Since(start)).
			Msg("request completed")
	})
}
func mapState(state domain.EventState) openapi.EventsResponseState {
	if state == domain.EventStateFinished {
		return openapi.Finished
	}
	return openapi.Started
}
