package service

import (
	"context"
	"slices"
	"strings"

	"github.com/namansahu2606/notes-api/internal/model"
	"github.com/namansahu2606/notes-api/pkg/apperror"
)

const defaultPriority = "medium"

var (
	ErrNotFound  = model.ErrNotFound
	ErrForbidden = apperror.Forbidden("You do not have access to this note")
)

type NoteRepository interface {
	Create(ctx context.Context, n model.Note) (model.Note, error)
	List(ctx context.Context, userID uint, query model.NoteQuery) ([]model.Note, error)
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

func (s *NoteService) Create(ctx context.Context, actor Actor, title, body, priority string, pinned bool) (model.Note, error) {
	title = strings.TrimSpace(title)
	if err := validateTitle(title); err != nil {
		return model.Note{}, err
	}
	if priority == "" {
		priority = defaultPriority
	}
	return s.repo.Create(ctx, model.Note{
		UserID:   actor.UserID,
		Title:    title,
		Body:     body,
		Priority: priority,
		Pinned:   pinned,
	})
}

func (s *NoteService) List(ctx context.Context, actor Actor, search, sort string) ([]model.Note, error) {
	order := model.SortNewest
	if sort != "" {
		order = model.NoteSort(sort)
		if !slices.Contains(model.NoteSorts, order) {
			return nil, apperror.Validation("Query is invalid", map[string]string{
				"sort": "must be one of: " + sortList(),
			})
		}
	}
	return s.repo.List(ctx, actor.UserID, model.NoteQuery{Search: strings.TrimSpace(search), Sort: order})
}

func sortList() string {
	names := make([]string, len(model.NoteSorts))
	for i, s := range model.NoteSorts {
		names[i] = string(s)
	}
	return strings.Join(names, " ")
}

func (s *NoteService) Get(ctx context.Context, actor Actor, id uint) (model.Note, error) {
	note, err := s.repo.Get(ctx, id)
	if err != nil {
		return model.Note{}, err
	}
	if note.UserID != actor.UserID {
		return model.Note{}, ErrForbidden
	}
	return note, nil
}

func (s *NoteService) Update(ctx context.Context, actor Actor, id uint, title, body, priority string) (model.Note, error) {
	title = strings.TrimSpace(title)
	if err := validateTitle(title); err != nil {
		return model.Note{}, err
	}
	if _, err := s.Get(ctx, actor, id); err != nil {
		return model.Note{}, err
	}
	return s.repo.Update(ctx, id, title, body, priority)
}

func (s *NoteService) Delete(ctx context.Context, actor Actor, id uint) error {
	note, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if note.UserID != actor.UserID && !actor.IsAdmin() {
		return ErrForbidden
	}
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
