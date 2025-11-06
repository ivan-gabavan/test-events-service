package validation

import (
	"regexp"

	"github.com/go-playground/validator/v10"
)

var typeRegexp = regexp.MustCompile(`^[a-z0-9]+$`)

func NewValidator() (*validator.Validate, error) {
	validate := validator.New(validator.WithRequiredStructEnabled())

	if err := validate.RegisterValidation("event_type", validateEventType); err != nil {
		return nil, err
	}

	return validate, nil
}

func validateEventType(fl validator.FieldLevel) bool {
	value, ok := fl.Field().Interface().(string)
	if !ok {
		return false
	}
	if value == "" {
		return false
	}
	return typeRegexp.MatchString(value)
}
