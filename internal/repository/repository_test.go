package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/namansahu2606/notes-api/internal/database"
	"github.com/namansahu2606/notes-api/internal/model"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const defaultTestDSN = "postgres://postgres:postgres@localhost:5432/notes_test?sslmode=disable"

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: skipped with -short")
	}
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = defaultTestDSN
	}
	db, err := database.Connect(dsn, zap.NewNop())
	if err != nil {
		t.Fatalf("connect to test database (start Docker and the notes-db container, or set TEST_DATABASE_URL, or run go test -short): %v", err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.Note{}, &model.RefreshToken{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func createUser(t *testing.T, db *gorm.DB, users *GormUserRepository, prefix string) model.User {
	t.Helper()
	u, err := users.Create(context.Background(), model.User{
		Email:        fmt.Sprintf("%s%d@example.com", prefix, time.Now().UnixNano()),
		PasswordHash: "hash",
		Role:         "user",
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	t.Cleanup(func() { db.Delete(&model.User{}, u.ID) })
	return u
}

func titlesOf(notes []model.Note) []string {
	titles := []string{}
	for _, n := range notes {
		titles = append(titles, n.Title)
	}
	return titles
}

func TestRepositoriesIntegration(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	users := NewGormUserRepository(db)
	notes := NewGormNoteRepository(db)
	tokens := NewGormRefreshTokenRepository(db)

	t.Run("users", func(t *testing.T) {
		u := createUser(t, db, users, "repo-user")

		if _, err := users.Create(ctx, model.User{Email: u.Email, PasswordHash: "x", Role: "user"}); !errors.Is(err, model.ErrDuplicateEmail) {
			t.Errorf("duplicate email error = %v, want ErrDuplicateEmail (unique index)", err)
		}
		if got, err := users.FindByEmail(ctx, u.Email); err != nil || got.ID != u.ID {
			t.Errorf("FindByEmail = %+v, %v", got, err)
		}
		if got, err := users.FindByID(ctx, u.ID); err != nil || got.Email != u.Email {
			t.Errorf("FindByID = %+v, %v", got, err)
		}
		if _, err := users.FindByEmail(ctx, "missing@example.com"); !errors.Is(err, model.ErrUserNotFound) {
			t.Errorf("FindByEmail missing error = %v", err)
		}
		if _, err := users.FindByID(ctx, 0); !errors.Is(err, model.ErrUserNotFound) {
			t.Errorf("FindByID missing error = %v", err)
		}
		list, err := users.List(ctx)
		if err != nil || !slices.ContainsFunc(list, func(x model.User) bool { return x.ID == u.ID }) {
			t.Errorf("List does not contain the new user: %v", err)
		}
	})

	t.Run("notes CRUD", func(t *testing.T) {
		owner := createUser(t, db, users, "repo-notes")

		n, err := notes.Create(ctx, model.Note{UserID: owner.ID, Title: "Draft", Body: "b", Priority: "high"})
		if err != nil || n.ID == 0 {
			t.Fatalf("Create = %+v, %v", n, err)
		}
		if _, err := notes.Create(ctx, model.Note{UserID: 0, Title: "Orphan", Priority: "low"}); err == nil {
			t.Error("note without a valid owner was accepted; foreign key missing")
		}

		got, err := notes.Get(ctx, n.ID)
		if err != nil || got.Title != "Draft" || got.UserID != owner.ID {
			t.Errorf("Get = %+v, %v", got, err)
		}

		updated, err := notes.Update(ctx, n.ID, "Final", "new body", "")
		if err != nil || updated.Title != "Final" || updated.Body != "new body" || updated.Priority != "high" {
			t.Errorf("Update with empty priority = %+v, %v; want priority kept", updated, err)
		}
		if _, err := notes.Update(ctx, n.ID, "Final", "", "low"); err != nil {
			t.Fatal(err)
		}
		if got, _ := notes.Get(ctx, n.ID); got.Priority != "low" || got.Body != "" {
			t.Errorf("after second update = %+v; want empty body saved and priority low", got)
		}
		if _, err := notes.Update(ctx, 0, "x", "", ""); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("Update missing error = %v", err)
		}

		if err := notes.Delete(ctx, n.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := notes.Get(ctx, n.ID); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("Get after delete error = %v", err)
		}
		if err := notes.Delete(ctx, n.ID); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("second Delete error = %v", err)
		}
	})

	t.Run("list scope and sort", func(t *testing.T) {
		owner := createUser(t, db, users, "repo-sort")
		other := createUser(t, db, users, "repo-sort-other")
		for _, title := range []string{"banana", "apple", "cherry"} {
			if _, err := notes.Create(ctx, model.Note{UserID: owner.ID, Title: title, Priority: "medium"}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(2 * time.Millisecond)
		}
		if _, err := notes.Create(ctx, model.Note{UserID: other.ID, Title: "Avocado", Priority: "medium"}); err != nil {
			t.Fatal(err)
		}

		tests := []struct {
			sort model.NoteSort
			want []string
		}{
			{model.SortNewest, []string{"cherry", "apple", "banana"}},
			{model.SortOldest, []string{"banana", "apple", "cherry"}},
			{model.SortTitleAsc, []string{"apple", "banana", "cherry"}},
			{model.SortTitleDesc, []string{"cherry", "banana", "apple"}},
			{model.SortRecentUpdate, []string{"cherry", "apple", "banana"}},
			{model.SortOldestUpdate, []string{"banana", "apple", "cherry"}},
			{"", []string{"cherry", "apple", "banana"}},
		}
		for _, tt := range tests {
			got, err := notes.List(ctx, owner.ID, model.NoteQuery{Sort: tt.sort})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(titlesOf(got), tt.want) {
				t.Errorf("sort %q = %q, want %q", tt.sort, titlesOf(got), tt.want)
			}
		}

		got, _ := notes.List(ctx, owner.ID, model.NoteQuery{Search: "AN", Sort: model.SortTitleAsc})
		if !slices.Equal(titlesOf(got), []string{"banana"}) {
			t.Errorf("case-insensitive search = %q, want [banana]", titlesOf(got))
		}
	})

	t.Run("refresh tokens", func(t *testing.T) {
		owner := createUser(t, db, users, "repo-refresh")
		hash := fmt.Sprintf("%064d", time.Now().UnixNano())
		expires := time.Now().Add(time.Hour).Truncate(time.Microsecond)

		if err := tokens.Create(ctx, model.RefreshToken{UserID: owner.ID, TokenHash: hash, ExpiresAt: expires}); err != nil {
			t.Fatal(err)
		}
		if err := tokens.Create(ctx, model.RefreshToken{UserID: owner.ID, TokenHash: hash, ExpiresAt: expires}); err == nil {
			t.Error("duplicate token hash accepted; unique index missing")
		}

		got, err := tokens.Consume(ctx, hash)
		if err != nil || got.UserID != owner.ID || !got.ExpiresAt.Equal(expires) {
			t.Errorf("Consume = %+v, %v; want the stored row returned", got, err)
		}
		if _, err := tokens.Consume(ctx, hash); !errors.Is(err, model.ErrRefreshTokenNotFound) {
			t.Errorf("second Consume error = %v, want ErrRefreshTokenNotFound", err)
		}

		if err := tokens.Create(ctx, model.RefreshToken{UserID: owner.ID, TokenHash: hash, ExpiresAt: expires}); err != nil {
			t.Fatal(err)
		}
		if err := tokens.Delete(ctx, hash); err != nil {
			t.Fatal(err)
		}
		if _, err := tokens.Consume(ctx, hash); !errors.Is(err, model.ErrRefreshTokenNotFound) {
			t.Errorf("Consume after Delete error = %v", err)
		}
	})

	t.Run("deleting a user cascades", func(t *testing.T) {
		owner := createUser(t, db, users, "repo-cascade")
		n, err := notes.Create(ctx, model.Note{UserID: owner.ID, Title: "Goes away", Priority: "low"})
		if err != nil {
			t.Fatal(err)
		}
		hash := fmt.Sprintf("%064d", time.Now().UnixNano())
		if err := tokens.Create(ctx, model.RefreshToken{UserID: owner.ID, TokenHash: hash, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}

		if err := db.Delete(&model.User{}, owner.ID).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := notes.Get(ctx, n.ID); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("note survived its owner: %v", err)
		}
		if _, err := tokens.Consume(ctx, hash); !errors.Is(err, model.ErrRefreshTokenNotFound) {
			t.Errorf("refresh token survived its owner: %v", err)
		}
	})
}

func TestListSearchCannotEscapeOwnerScope(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	users := NewGormUserRepository(db)
	notes := NewGormNoteRepository(db)

	caller := createUser(t, db, users, "caller")
	other := createUser(t, db, users, "other")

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
		{"stacked statement", "'; DROP TABLE notes;--", []string{}},
		{"comment out the owner filter", "%' OR user_id <> 0 --", []string{}},
		{"percent is literal", "%", []string{"100% done"}},
		{"underscore is literal", "_", []string{}},
		{"normal search", "go", []string{"Learning Go"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := notes.List(ctx, caller.ID, model.NoteQuery{Search: tt.search, Sort: model.SortTitleAsc})
			if err != nil {
				t.Fatalf("List() error = %v", err)
			}
			for _, n := range got {
				if n.UserID != caller.ID {
					t.Errorf("returned note %d owned by user %d, want only user %d", n.ID, n.UserID, caller.ID)
				}
			}
			if !slices.Equal(titlesOf(got), tt.want) {
				t.Errorf("titles = %q, want %q", titlesOf(got), tt.want)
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
