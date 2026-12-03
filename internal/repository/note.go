package repository

import (
	"context"
	"errors"
	"strings"

	"github.com/namansahu2606/notes-api/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type GormNoteRepository struct {
	db *gorm.DB
}

func NewGormNoteRepository(db *gorm.DB) *GormNoteRepository {
	return &GormNoteRepository{db: db}
}

func (r *GormNoteRepository) Create(ctx context.Context, n model.Note) (model.Note, error) {
	if err := r.db.WithContext(ctx).Create(&n).Error; err != nil {
		return model.Note{}, err
	}
	return n, nil
}

func (r *GormNoteRepository) List(ctx context.Context, userID uint, query model.NoteQuery) ([]model.Note, error) {
	notes := []model.Note{}
	q := r.db.WithContext(ctx).Where("user_id = ?", userID)
	if query.Search != "" {
		q = q.Where("title ILIKE ?", "%"+escapeLike(query.Search)+"%")
	}
	q = q.Order(orderBy(query.Sort))
	if err := q.Find(&notes).Error; err != nil {
		return nil, err
	}
	return notes, nil
}

func (r *GormNoteRepository) Get(ctx context.Context, id uint) (model.Note, error) {
	var n model.Note
	if err := r.db.WithContext(ctx).First(&n, id).Error; err != nil {
		return model.Note{}, mapError(err)
	}
	return n, nil
}

func (r *GormNoteRepository) Update(ctx context.Context, id uint, title, body, priority string) (model.Note, error) {
	var n model.Note
	if err := r.db.WithContext(ctx).First(&n, id).Error; err != nil {
		return model.Note{}, mapError(err)
	}
	fields := []any{"Title", "Body"}
	if priority != "" {
		fields = append(fields, "Priority")
	}
	err := r.db.WithContext(ctx).Model(&n).
		Select(fields[0], fields[1:]...).
		Updates(model.Note{Title: title, Body: body, Priority: priority}).Error
	if err != nil {
		return model.Note{}, err
	}
	return n, nil
}

func (r *GormNoteRepository) Delete(ctx context.Context, id uint) error {
	res := r.db.WithContext(ctx).Delete(&model.Note{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return model.ErrNotFound
	}
	return nil
}

func orderBy(sort model.NoteSort) clause.OrderBy {
	column, desc := "created_at", true
	switch sort {
	case model.SortOldest:
		column, desc = "created_at", false
	case model.SortRecentUpdate:
		column, desc = "updated_at", true
	case model.SortOldestUpdate:
		column, desc = "updated_at", false
	case model.SortTitleAsc:
		column, desc = "title", false
	case model.SortTitleDesc:
		column, desc = "title", true
	}
	return clause.OrderBy{Columns: []clause.OrderByColumn{
		{Column: clause.Column{Name: column}, Desc: desc},
		{Column: clause.Column{Name: "id"}, Desc: desc},
	}}
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}

func mapError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.ErrNotFound
	}
	return err
}
