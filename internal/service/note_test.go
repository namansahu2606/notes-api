package service

import (
	"context"
	"errors"
	"testing"

	"github.com/namansahu2606/notes-api/internal/model"
	"github.com/namansahu2606/notes-api/pkg/apperror"
)

var (
	alice = Actor{UserID: 1, Role: RoleUser}
	bob   = Actor{UserID: 2, Role: RoleUser}
	admin = Actor{UserID: 3, Role: RoleAdmin}
)

func newTestNoteService(t *testing.T) (*NoteService, *fakeNoteRepo) {
	t.Helper()
	repo := newFakeNoteRepo()
	return NewNoteService(repo), repo
}

func seedNote(t *testing.T, svc *NoteService, owner Actor, title string) model.Note {
	t.Helper()
	n, err := svc.Create(context.Background(), owner, title, "body", "", false)
	if err != nil {
		t.Fatalf("seed note: %v", err)
	}
	return n
}

func TestNoteCreate(t *testing.T) {
	tests := []struct {
		name         string
		title        string
		priority     string
		wantCode     string
		wantTitle    string
		wantPriority string
	}{
		{"valid", "Learning Go", "high", "", "Learning Go", "high"},
		{"priority defaults to medium", "Learning Go", "", "", "Learning Go", "medium"},
		{"title is trimmed", "  Learning Go  ", "low", "", "Learning Go", "low"},
		{"two multi-byte characters are enough", "日本", "", "", "日本", "medium"},
		{"empty title", "", "", apperror.CodeValidationFailed, "", ""},
		{"only spaces", "     ", "", apperror.CodeValidationFailed, "", ""},
		{"one character after trimming", "  a  ", "", apperror.CodeValidationFailed, "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo := newTestNoteService(t)

			note, err := svc.Create(context.Background(), alice, tt.title, "body", tt.priority, true)

			if tt.wantCode != "" {
				if got := errorCode(err); got != tt.wantCode {
					t.Fatalf("Create() error = %v (code %q), want code %q", err, got, tt.wantCode)
				}
				if len(repo.notes) != 0 {
					t.Error("invalid note was stored")
				}
				return
			}
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if note.Title != tt.wantTitle || note.Priority != tt.wantPriority {
				t.Errorf("got title %q priority %q, want %q %q", note.Title, note.Priority, tt.wantTitle, tt.wantPriority)
			}
			if note.UserID != alice.UserID {
				t.Errorf("UserID = %d, want owner %d", note.UserID, alice.UserID)
			}
			if !note.Pinned {
				t.Error("Pinned = false, want true")
			}
		})
	}
}

func TestNoteOwnership(t *testing.T) {
	tests := []struct {
		name    string
		actor   Actor
		action  string
		noteID  uint
		wantErr error
	}{
		{"owner can get", alice, "get", 1, nil},
		{"other user cannot get", bob, "get", 1, ErrForbidden},
		{"admin cannot read others' notes", admin, "get", 1, ErrForbidden},
		{"owner can update", alice, "update", 1, nil},
		{"other user cannot update", bob, "update", 1, ErrForbidden},
		{"admin cannot update others' notes", admin, "update", 1, ErrForbidden},
		{"update missing note", alice, "update", 99, ErrNotFound},
		{"owner can delete", alice, "delete", 1, nil},
		{"other user cannot delete", bob, "delete", 1, ErrForbidden},
		{"admin can delete any note", admin, "delete", 1, nil},
		{"delete missing note", alice, "delete", 99, ErrNotFound},
		{"get missing note", alice, "get", 99, ErrNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo := newTestNoteService(t)
			seedNote(t, svc, alice, "Alice's note")
			ctx := context.Background()

			var err error
			switch tt.action {
			case "get":
				_, err = svc.Get(ctx, tt.actor, tt.noteID)
			case "update":
				_, err = svc.Update(ctx, tt.actor, tt.noteID, "Changed", "new body", "high")
			case "delete":
				err = svc.Delete(ctx, tt.actor, tt.noteID)
			}

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("%s error = %v, want %v", tt.action, err, tt.wantErr)
			}
			if tt.wantErr != nil && tt.noteID == 1 {
				stored := repo.notes[1]
				if stored.Title != "Alice's note" {
					t.Errorf("note changed by a forbidden %s: title %q", tt.action, stored.Title)
				}
			}
			if tt.action == "delete" && tt.wantErr == nil {
				if _, ok := repo.notes[1]; ok {
					t.Error("note still exists after delete")
				}
			}
		})
	}
}

func TestNoteUpdateValidatesTitle(t *testing.T) {
	svc, repo := newTestNoteService(t)
	seedNote(t, svc, alice, "Alice's note")

	_, err := svc.Update(context.Background(), alice, 1, " x ", "", "")
	if got := errorCode(err); got != apperror.CodeValidationFailed {
		t.Fatalf("Update() code = %q, want %q", got, apperror.CodeValidationFailed)
	}
	if repo.notes[1].Title != "Alice's note" {
		t.Error("note changed despite invalid title")
	}
}

func TestNoteList(t *testing.T) {
	tests := []struct {
		name      string
		actor     Actor
		search    string
		sort      string
		wantCode  string
		wantCount int
		wantQuery model.NoteQuery
	}{
		{"only own notes", alice, "", "", "", 2, model.NoteQuery{Sort: model.SortNewest}},
		{"other user sees only theirs", bob, "", "", "", 1, model.NoteQuery{Sort: model.SortNewest}},
		{"admin list is scoped too", admin, "", "", "", 0, model.NoteQuery{Sort: model.SortNewest}},
		{"search is trimmed", alice, "  go  ", "title", "", 2, model.NoteQuery{Search: "go", Sort: model.SortTitleAsc}},
		{"every allowed sort works", alice, "", "-updated_at", "", 2, model.NoteQuery{Sort: model.SortRecentUpdate}},
		{"unknown sort", alice, "", "priority", apperror.CodeValidationFailed, 0, model.NoteQuery{}},
		{"sort injection attempt", alice, "", "title; DROP TABLE notes", apperror.CodeValidationFailed, 0, model.NoteQuery{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo := newTestNoteService(t)
			seedNote(t, svc, alice, "Alice one")
			seedNote(t, svc, alice, "Alice two")
			seedNote(t, svc, bob, "Bob one")

			notes, err := svc.List(context.Background(), tt.actor, tt.search, tt.sort)

			if tt.wantCode != "" {
				if got := errorCode(err); got != tt.wantCode {
					t.Fatalf("List() code = %q, want %q", got, tt.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatalf("List() error = %v", err)
			}
			if len(notes) != tt.wantCount {
				t.Errorf("got %d notes, want %d", len(notes), tt.wantCount)
			}
			for _, n := range notes {
				if n.UserID != tt.actor.UserID {
					t.Errorf("note %d belongs to user %d, listed for user %d", n.ID, n.UserID, tt.actor.UserID)
				}
			}
			if repo.lastQuery != tt.wantQuery {
				t.Errorf("repository query = %+v, want %+v", repo.lastQuery, tt.wantQuery)
			}
		})
	}
}
