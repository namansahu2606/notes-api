package response

import (
	"errors"
	"strings"

	"github.com/go-playground/validator/v10"
)

type ErrorResponse struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Details map[string]string `json:"details,omitempty"`
}

func ValidationDetails(err error) map[string]string {
	out := map[string]string{}
	var ve validator.ValidationErrors
	if errors.As(err, &ve) {
		for _, fe := range ve {
			field := strings.ToLower(fe.Field())
			switch fe.Tag() {
			case "required":
				out[field] = "is required"
			case "min":
				out[field] = "must be at least " + fe.Param() + " characters"
			case "max":
				out[field] = "must be at most " + fe.Param() + " characters"
			case "oneof":
				out[field] = "must be one of: " + fe.Param()
			case "email":
				out[field] = "must be a valid email address"
			default:
				out[field] = "is invalid"
			}
		}
	}
	return out
}
