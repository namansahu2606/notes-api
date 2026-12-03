package repository

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/namansahu2606/notes-api/internal/database"
	"github.com/namansahu2606/notes-api/internal/model"
)

func TestListSearchCannotEscapeOwnerScope(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run repository tests against PostgreSQL")
	}
	db, err := database.Connect(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.Note{}); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	users := NewGormUserRepository(db)
	notes := NewGormNoteRepository(db)

	suffix := time.Now().UnixNano()
	caller, err := users.Create(ctx, model.User{Email: fmt.Sprintf("caller%d@example.com", suffix), PasswordHash: "x", Role: "user"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := users.Create(ctx, model.User{Email: fmt.Sprintf("other%d@example.com", suffix), PasswordHash: "x", Role: "user"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Delete(&model.User{}, []uint{caller.ID, other.ID})
	})

	seed := map[uint][]string{
		caller.ID: {"Learning Go", "Quote ' OR '1'='1 in a title", "100% done"},
		other.ID:  {"Other secret", "Other ' OR '1'='1 note", "Other 100% sure"},
	}
	for owner, titles := range seed {
		for _, title := range titles {
			if _, err := notes.Create(ctx, model.Note{UserID: owner, Title: title, Priority: "medium"}); err != nil {
				t.Fatal(err)
			}
		}
	}

	tests := []struct {
		name   string
		search string
		want   []string
	}{
		{"classic OR injection", "' OR '1'='1", []string{"Quote ' OR '1'='1 in a title"}},
		{"stacked statement", "'; DROP TABLE notes;--", nil},
		{"comment out the owner filter", "%' OR user_id <> 0 --", nil},
		{"percent is literal", "%", []string{"100% done"}},
		{"underscore is literal", "_", nil},
		{"normal search", "go", []string{"Learning Go"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := notes.List(ctx, caller.ID, model.NoteQuery{Search: tt.search, Sort: model.SortTitleAsc})
			if err != nil {
				t.Fatalf("List() error = %v", err)
			}
			var titles []string
			for _, n := range got {
				if n.UserID != caller.ID {
					t.Errorf("returned note %d owned by user %d, want only user %d", n.ID, n.UserID, caller.ID)
				}
				titles = append(titles, n.Title)
			}
			if !slices.Equal(titles, tt.want) {
				t.Errorf("titles = %q, want %q", titles, tt.want)
			}
		})
	}

	var count int64
	if err := db.Model(&model.Note{}).Where("user_id IN ?", []uint{caller.ID, other.ID}).Count(&count).Error; err != nil {
		t.Fatalf("notes table unusable after injection attempts: %v", err)
	}
	if count != 6 {
		t.Errorf("notes count = %d, want 6", count)
	}
}
