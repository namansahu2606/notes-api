package service

import (
	"context"
	"strings"

	"github.com/namansahu2606/notes-api/internal/model"
	"github.com/namansahu2606/notes-api/pkg/apperror"
)

const defaultPriority = "medium"

var ErrNotFound = model.ErrNotFound

type NoteRepository interface {
	Create(ctx context.Context, n model.Note) (model.Note, error)
	List(ctx context.Context, search string) ([]model.Note, error)
	Get(ctx context.Context, id uint) (model.Note, error)
	Update(ctx context.Context, id uint, title, body, priority string) (model.Note, error)
	Delete(ctx context.Context, id uint) error
}

type NoteService struct {
	repo NoteRepository
}

func NewNoteService(repo NoteRepository) *NoteService {
	return &NoteService{repo: repo}
}

func (s *NoteService) Create(ctx context.Context, title, body, priority string, pinned bool) (model.Note, error) {
	title = strings.TrimSpace(title)
	if err := validateTitle(title); err != nil {
		return model.Note{}, err
	}
	if priority == "" {
		priority = defaultPriority
	}
	return s.repo.Create(ctx, model.Note{Title: title, Body: body, Priority: priority, Pinned: pinned})
}

func (s *NoteService) List(ctx context.Context, search string) ([]model.Note, error) {
	return s.repo.List(ctx, strings.TrimSpace(search))
}

func (s *NoteService) Get(ctx context.Context, id uint) (model.Note, error) {
	return s.repo.Get(ctx, id)
}

func (s *NoteService) Update(ctx context.Context, id uint, title, body, priority string) (model.Note, error) {
	title = strings.TrimSpace(title)
	if err := validateTitle(title); err != nil {
		return model.Note{}, err
	}
	return s.repo.Update(ctx, id, title, body, priority)
}

func (s *NoteService) Delete(ctx context.Context, id uint) error {
	return s.repo.Delete(ctx, id)
}

func validateTitle(title string) error {
	if len([]rune(title)) < 2 {
		return apperror.Validation("Request body is invalid", map[string]string{
			"title": "must contain at least 2 non-space characters",
		})
	}
	return nil
}
