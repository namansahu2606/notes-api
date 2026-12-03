package handler

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/namansahu2606/notes-api/internal/model"
)

type fakeUserRepo struct {
	mu     sync.Mutex
	users  map[string]model.User
	nextID uint
}

func newFakeUserRepo() *fakeUserRepo {
	return &fakeUserRepo{users: map[string]model.User{}, nextID: 1}
}

func (r *fakeUserRepo) Create(ctx context.Context, u model.User) (model.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.users[u.Email]; ok {
		return model.User{}, model.ErrDuplicateEmail
	}
	u.ID = r.nextID
	r.nextID++
	r.users[u.Email] = u
	return u, nil
}

func (r *fakeUserRepo) FindByEmail(ctx context.Context, email string) (model.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.users[email]
	if !ok {
		return model.User{}, model.ErrUserNotFound
	}
	return u, nil
}

func (r *fakeUserRepo) FindByID(ctx context.Context, id uint) (model.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if u.ID == id {
			return u, nil
		}
	}
	return model.User{}, model.ErrUserNotFound
}

func (r *fakeUserRepo) List(ctx context.Context) ([]model.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	users := []model.User{}
	for _, u := range r.users {
		users = append(users, u)
	}
	slices.SortFunc(users, func(a, b model.User) int { return int(a.ID) - int(b.ID) })
	return users, nil
}

func (r *fakeUserRepo) setRole(email, role string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u := r.users[email]
	u.Role = role
	r.users[email] = u
}

type fakeRefreshRepo struct {
	mu     sync.Mutex
	tokens map[string]model.RefreshToken
}

func newFakeRefreshRepo() *fakeRefreshRepo {
	return &fakeRefreshRepo{tokens: map[string]model.RefreshToken{}}
}

func (r *fakeRefreshRepo) Create(ctx context.Context, t model.RefreshToken) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tokens[t.TokenHash] = t
	return nil
}

func (r *fakeRefreshRepo) Consume(ctx context.Context, hash string) (model.RefreshToken, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tokens[hash]
	if !ok {
		return model.RefreshToken{}, model.ErrRefreshTokenNotFound
	}
	delete(r.tokens, hash)
	return t, nil
}

func (r *fakeRefreshRepo) Delete(ctx context.Context, hash string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.tokens, hash)
	return nil
}

type fakeNoteRepo struct {
	mu        sync.Mutex
	notes     map[uint]model.Note
	nextID    uint
	lastQuery model.NoteQuery
	listErr   error
}

func newFakeNoteRepo() *fakeNoteRepo {
	return &fakeNoteRepo{notes: map[uint]model.Note{}, nextID: 1}
}

func (r *fakeNoteRepo) Create(ctx context.Context, n model.Note) (model.Note, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n.ID = r.nextID
	r.nextID++
	n.CreatedAt = time.Now()
	n.UpdatedAt = n.CreatedAt
	r.notes[n.ID] = n
	return n, nil
}

func (r *fakeNoteRepo) List(ctx context.Context, userID uint, query model.NoteQuery) ([]model.Note, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastQuery = query
	if r.listErr != nil {
		return nil, r.listErr
	}
	notes := []model.Note{}
	for _, n := range r.notes {
		if n.UserID == userID {
			notes = append(notes, n)
		}
	}
	slices.SortFunc(notes, func(a, b model.Note) int { return int(a.ID) - int(b.ID) })
	return notes, nil
}

func (r *fakeNoteRepo) Get(ctx context.Context, id uint) (model.Note, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n, ok := r.notes[id]
	if !ok {
		return model.Note{}, model.ErrNotFound
	}
	return n, nil
}

func (r *fakeNoteRepo) Update(ctx context.Context, id uint, title, body, priority string) (model.Note, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n, ok := r.notes[id]
	if !ok {
		return model.Note{}, model.ErrNotFound
	}
	n.Title, n.Body = title, body
	if priority != "" {
		n.Priority = priority
	}
	r.notes[id] = n
	return n, nil
}

func (r *fakeNoteRepo) Delete(ctx context.Context, id uint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.notes[id]; !ok {
		return model.ErrNotFound
	}
	delete(r.notes, id)
	return nil
}
