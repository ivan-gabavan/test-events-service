package dto

type StartEventRequest struct {
	Type string `json:"type" validate:"required,event_type"`
}

type FinishEventRequest struct {
	Type string `json:"type" validate:"required,event_type"`
}

type ListEventsQuery struct {
	Type   string `validate:"omitempty,event_type"`
	Offset *int64 `validate:"omitempty,gte=0"`
	Limit  *int64 `validate:"omitempty,gte=0,lte=100"`
}
