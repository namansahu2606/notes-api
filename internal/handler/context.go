package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/namansahu2606/notes-api/internal/service"
)

const (
	ctxUserID = "user_id"
	ctxRole   = "role"
)

func actorFrom(c *gin.Context) service.Actor {
	return service.Actor{UserID: c.GetUint(ctxUserID), Role: c.GetString(ctxRole)}
}
