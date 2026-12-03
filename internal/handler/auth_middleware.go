package handler

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/namansahu2606/notes-api/internal/service"
	"github.com/namansahu2606/notes-api/pkg/apperror"
)

func AuthRequired(auth *service.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || token == "" || strings.ContainsAny(token, " \t") {
			c.Error(service.ErrMissingToken)
			c.Abort()
			return
		}

		actor, err := auth.ParseAccessToken(token)
		if err != nil {
			c.Error(err)
			c.Abort()
			return
		}

		c.Set(ctxUserID, actor.UserID)
		c.Set(ctxRole, actor.Role)
		c.Next()
	}
}

func RequireRole(role string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetString(ctxRole) != role {
			c.Error(apperror.Forbidden("This action requires the " + role + " role"))
			c.Abort()
			return
		}
		c.Next()
	}
}
