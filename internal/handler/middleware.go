package handler

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/namansahu2606/notes-api/internal/service"
	"github.com/namansahu2606/notes-api/pkg/apperror"
	"github.com/namansahu2606/notes-api/pkg/response"
	"go.uber.org/zap"
)

func ErrorHandler(log *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()

		if len(c.Errors) == 0 || c.Writer.Written() {
			return
		}
		err := c.Errors.Last().Err

		var appErr *apperror.AppError
		switch {
		case errors.As(err, &appErr):
			c.AbortWithStatusJSON(statusFor(appErr.Code), response.ErrorResponse{
				Code:    appErr.Code,
				Message: appErr.Message,
				Details: appErr.Details,
			})
		case errors.Is(err, service.ErrNotFound):
			c.AbortWithStatusJSON(http.StatusNotFound, response.ErrorResponse{
				Code:    apperror.CodeNotFound,
				Message: "Note not found",
			})
		default:
			requestLog(c, log).Error("unexpected error", zap.Error(err))
			c.AbortWithStatusJSON(http.StatusInternalServerError, internalError())
		}
	}
}

func Recovery(log *zap.Logger) gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, recovered any) {
		requestLog(c, log).Error("panic recovered", zap.Any("panic", recovered), zap.Stack("stack"))
		c.AbortWithStatusJSON(http.StatusInternalServerError, internalError())
	})
}

func statusFor(code string) int {
	switch code {
	case apperror.CodeValidationFailed, apperror.CodeInvalidJSON:
		return http.StatusBadRequest
	case apperror.CodeNotFound:
		return http.StatusNotFound
	case apperror.CodeEmailTaken:
		return http.StatusConflict
	case apperror.CodeInvalidCredentials, apperror.CodeUnauthorized:
		return http.StatusUnauthorized
	case apperror.CodeForbidden:
		return http.StatusForbidden
	case apperror.CodeRateLimited:
		return http.StatusTooManyRequests
	default:
		return http.StatusInternalServerError
	}
}

func internalError() response.ErrorResponse {
	return response.ErrorResponse{Code: apperror.CodeInternal, Message: "Something went wrong"}
}
