package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/namansahu2606/notes-api/internal/model"
	"github.com/namansahu2606/notes-api/pkg/apperror"
)

const testSecret = "test-secret-that-is-at-least-32-characters"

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
	return users, nil
}

type fakeRefreshRepo struct {
	mu     sync.Mutex
	tokens map[string]model.RefreshToken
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

func newTestAuthService(t *testing.T) (*AuthService, *fakeUserRepo) {
	t.Helper()
	repo := newFakeUserRepo()
	svc := NewAuthService(repo, &fakeRefreshRepo{tokens: map[string]model.RefreshToken{}}, testSecret)
	return svc, repo
}

func errorCode(err error) string {
	var appErr *apperror.AppError
	if errors.As(err, &appErr) {
		return appErr.Code
	}
	return ""
}

func TestRegister(t *testing.T) {
	tests := []struct {
		name     string
		existing []string
		email    string
		password string
		wantCode string
	}{
		{"success", nil, "ana@example.com", "correct-horse", ""},
		{"email is normalised", nil, "  Ana@Example.COM ", "correct-horse", ""},
		{"duplicate email", []string{"ana@example.com"}, "ana@example.com", "correct-horse", apperror.CodeEmailTaken},
		{"duplicate email with different case", []string{"ana@example.com"}, "ANA@example.com", "correct-horse", apperror.CodeEmailTaken},
		{"short password", nil, "ana@example.com", "short", apperror.CodeValidationFailed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo := newTestAuthService(t)
			for _, email := range tt.existing {
				if _, err := svc.Register(context.Background(), email, "existing-password"); err != nil {
					t.Fatalf("seed %s: %v", email, err)
				}
			}

			user, err := svc.Register(context.Background(), tt.email, tt.password)

			if tt.wantCode != "" {
				if got := errorCode(err); got != tt.wantCode {
					t.Fatalf("Register() error = %v (code %q), want code %q", err, got, tt.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatalf("Register() error = %v", err)
			}

			wantEmail := strings.ToLower(strings.TrimSpace(tt.email))
			if user.Email != wantEmail {
				t.Errorf("Email = %q, want %q", user.Email, wantEmail)
			}
			if user.Role != "user" {
				t.Errorf("Role = %q, want user", user.Role)
			}
			stored := repo.users[wantEmail]
			if !strings.HasPrefix(stored.PasswordHash, "$2a$12$") {
				t.Errorf("stored hash = %q, want bcrypt cost 12 ($2a$12$...)", stored.PasswordHash)
			}
			if strings.Contains(stored.PasswordHash, tt.password) {
				t.Error("stored hash contains the plain-text password")
			}
		})
	}
}

func TestLogin(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		password string
		wantCode string
	}{
		{"success", "ana@example.com", "correct-horse", ""},
		{"success with different email case", "ANA@example.com", "correct-horse", ""},
		{"wrong password", "ana@example.com", "wrong-horse", apperror.CodeInvalidCredentials},
		{"unknown email", "bob@example.com", "correct-horse", apperror.CodeInvalidCredentials},
	}

	svc, _ := newTestAuthService(t)
	user, err := svc.Register(context.Background(), "ana@example.com", "correct-horse")
	if err != nil {
		t.Fatalf("seed user: %v", err)
	}
	fixedNow := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return fixedNow }

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pair, err := svc.Login(context.Background(), tt.email, tt.password)
			token := pair.AccessToken

			if tt.wantCode != "" {
				if got := errorCode(err); got != tt.wantCode {
					t.Fatalf("Login() error = %v (code %q), want code %q", err, got, tt.wantCode)
				}
				if token != "" {
					t.Errorf("Login() returned a token on failure")
				}
				return
			}
			if err != nil {
				t.Fatalf("Login() error = %v", err)
			}

			claims := &Claims{}
			parsed, err := jwt.ParseWithClaims(token, claims, func(tok *jwt.Token) (any, error) {
				return []byte(testSecret), nil
			}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithTimeFunc(func() time.Time { return fixedNow }))
			if err != nil || !parsed.Valid {
				t.Fatalf("token does not verify: %v", err)
			}
			if claims.Subject != strconv.FormatUint(uint64(user.ID), 10) {
				t.Errorf("sub = %q, want %d", claims.Subject, user.ID)
			}
			if claims.Role != "user" {
				t.Errorf("role = %q, want user", claims.Role)
			}
			if !claims.IssuedAt.Time.Equal(fixedNow) {
				t.Errorf("iat = %v, want %v", claims.IssuedAt.Time, fixedNow)
			}
			if got := claims.ExpiresAt.Time.Sub(claims.IssuedAt.Time); got != 15*time.Minute {
				t.Errorf("exp - iat = %v, want 15m", got)
			}
		})
	}
}

func TestLoginTokenRejectedWithOtherSecret(t *testing.T) {
	svc, _ := newTestAuthService(t)
	if _, err := svc.Register(context.Background(), "ana@example.com", "correct-horse"); err != nil {
		t.Fatal(err)
	}
	pair, err := svc.Login(context.Background(), "ana@example.com", "correct-horse")
	if err != nil {
		t.Fatal(err)
	}
	_, err = jwt.Parse(pair.AccessToken, func(*jwt.Token) (any, error) {
		return []byte("a-completely-different-secret-value-123"), nil
	})
	if err == nil {
		t.Error("token verified with the wrong secret")
	}
}
