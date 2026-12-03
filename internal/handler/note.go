package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/namansahu2606/notes-api/internal/service"
	"github.com/namansahu2606/notes-api/pkg/apperror"
	"github.com/namansahu2606/notes-api/pkg/response"
)

type CreateNoteRequest struct {
	Title    string `json:"title"    binding:"required,min=2,max=200"`
	Body     string `json:"body"     binding:"max=10000"`
	Priority string `json:"priority" binding:"omitempty,oneof=low medium high"`
	Pinned   bool   `json:"pinned"`
}

type UpdateNoteRequest struct {
	Title    string `json:"title"    binding:"required,min=2,max=200"`
	Body     string `json:"body"     binding:"max=10000"`
	Priority string `json:"priority" binding:"omitempty,oneof=low medium high"`
}

type NoteHandler struct {
	svc *service.NoteService
}

func NewNoteHandler(svc *service.NoteService) *NoteHandler {
	return &NoteHandler{svc: svc}
}

func (h *NoteHandler) Create(c *gin.Context) {
	var req CreateNoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(bindError(err))
		return
	}
	note, err := h.svc.Create(c.Request.Context(), actorFrom(c), req.Title, req.Body, req.Priority, req.Pinned)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, note)
}

func (h *NoteHandler) List(c *gin.Context) {
	notes, err := h.svc.List(c.Request.Context(), actorFrom(c), c.Query("search"), c.Query("sort"))
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, notes)
}

func (h *NoteHandler) Get(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		c.Error(err)
		return
	}
	note, err := h.svc.Get(c.Request.Context(), actorFrom(c), id)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, note)
}

func (h *NoteHandler) Update(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		c.Error(err)
		return
	}
	var req UpdateNoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(bindError(err))
		return
	}
	note, err := h.svc.Update(c.Request.Context(), actorFrom(c), id, req.Title, req.Body, req.Priority)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, note)
}

func (h *NoteHandler) Delete(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		c.Error(err)
		return
	}
	if err := h.svc.Delete(c.Request.Context(), actorFrom(c), id); err != nil {
		c.Error(err)
		return
	}
	c.Status(http.StatusNoContent)
}

func parseID(c *gin.Context) (uint, error) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		return 0, apperror.Validation("Note id is invalid", map[string]string{
			"id": "must be a positive integer",
		})
	}
	return uint(id), nil
}

func bindError(err error) error {
	var ve validator.ValidationErrors
	if errors.As(err, &ve) {
		return apperror.Validation("Request body is invalid", response.ValidationDetails(err))
	}
	return apperror.InvalidJSON("Request body is not valid JSON")
}
