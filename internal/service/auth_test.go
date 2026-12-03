package service

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/namansahu2606/notes-api/internal/model"
	"github.com/namansahu2606/notes-api/pkg/apperror"
	"golang.org/x/crypto/bcrypt"
)

const testSecret = "test-secret-that-is-at-least-32-characters"

var fixedNow = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

type authFixture struct {
	svc     *AuthService
	users   *fakeUserRepo
	refresh *fakeRefreshRepo
	now     time.Time
}

func newAuthFixture(t *testing.T) *authFixture {
	t.Helper()
	f := &authFixture{users: newFakeUserRepo(), refresh: newFakeRefreshRepo(), now: fixedNow}
	f.svc = NewAuthService(f.users, f.refresh, testSecret, bcrypt.MinCost)
	f.svc.now = func() time.Time { return f.now }
	return f
}

func (f *authFixture) register(t *testing.T, email string) model.User {
	t.Helper()
	u, err := f.svc.Register(context.Background(), email, "correct-horse")
	if err != nil {
		t.Fatalf("register %s: %v", email, err)
	}
	return u
}

func (f *authFixture) login(t *testing.T, email string) TokenPair {
	t.Helper()
	pair, err := f.svc.Login(context.Background(), email, "correct-horse")
	if err != nil {
		t.Fatalf("login %s: %v", email, err)
	}
	return pair
}

func errorCode(err error) string {
	var appErr *apperror.AppError
	if errors.As(err, &appErr) {
		return appErr.Code
	}
	return ""
}

func signToken(t *testing.T, method jwt.SigningMethod, key any, claims jwt.Claims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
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
		{"blank email", nil, "   ", "correct-horse", apperror.CodeValidationFailed},
		{"short password", nil, "ana@example.com", "short", apperror.CodeValidationFailed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newAuthFixture(t)
			for _, email := range tt.existing {
				f.register(t, email)
			}

			user, err := f.svc.Register(context.Background(), tt.email, tt.password)

			if tt.wantCode != "" {
				if got := errorCode(err); got != tt.wantCode {
					t.Fatalf("Register() error = %v (code %q), want code %q", err, got, tt.wantCode)
				}
				if len(f.users.users) != len(tt.existing) {
					t.Error("a user was stored despite the error")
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
			if user.Role != RoleUser {
				t.Errorf("Role = %q, want %q", user.Role, RoleUser)
			}
			stored := f.users.users[wantEmail]
			if cost, err := bcrypt.Cost([]byte(stored.PasswordHash)); err != nil || cost != bcrypt.MinCost {
				t.Errorf("stored hash cost = %d (%v), want the configured cost %d", cost, err, bcrypt.MinCost)
			}
			if strings.Contains(stored.PasswordHash, tt.password) {
				t.Error("stored hash contains the plain-text password")
			}
		})
	}
}

func TestProductionBcryptCost(t *testing.T) {
	if BcryptCost < 12 {
		t.Errorf("BcryptCost = %d, want at least 12", BcryptCost)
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
		{"success with different email case", "  ANA@example.com", "correct-horse", ""},
		{"wrong password", "ana@example.com", "wrong-horse", apperror.CodeInvalidCredentials},
		{"empty password", "ana@example.com", "", apperror.CodeInvalidCredentials},
		{"unknown email", "bob@example.com", "correct-horse", apperror.CodeInvalidCredentials},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newAuthFixture(t)
			user := f.register(t, "ana@example.com")

			pair, err := f.svc.Login(context.Background(), tt.email, tt.password)

			if tt.wantCode != "" {
				if got := errorCode(err); got != tt.wantCode {
					t.Fatalf("Login() error = %v (code %q), want code %q", err, got, tt.wantCode)
				}
				if pair != (TokenPair{}) {
					t.Error("Login() returned tokens on failure")
				}
				if f.refresh.count() != 0 {
					t.Error("a refresh token was stored on failure")
				}
				return
			}
			if err != nil {
				t.Fatalf("Login() error = %v", err)
			}

			claims := &Claims{}
			_, err = jwt.ParseWithClaims(pair.AccessToken, claims, func(*jwt.Token) (any, error) {
				return []byte(testSecret), nil
			}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithTimeFunc(func() time.Time { return fixedNow }))
			if err != nil {
				t.Fatalf("access token does not verify: %v", err)
			}
			if claims.Subject != strconv.FormatUint(uint64(user.ID), 10) {
				t.Errorf("sub = %q, want %d", claims.Subject, user.ID)
			}
			if claims.Role != RoleUser {
				t.Errorf("role = %q, want %q", claims.Role, RoleUser)
			}
			if !claims.IssuedAt.Time.Equal(fixedNow) {
				t.Errorf("iat = %v, want %v", claims.IssuedAt.Time, fixedNow)
			}
			if got := claims.ExpiresAt.Time.Sub(claims.IssuedAt.Time); got != TokenTTL {
				t.Errorf("exp - iat = %v, want %v", got, TokenTTL)
			}

			raw, err := base64.RawURLEncoding.DecodeString(pair.RefreshToken)
			if err != nil || len(raw) != 32 {
				t.Errorf("refresh token is not 32 random bytes in base64url: %q", pair.RefreshToken)
			}
			stored, ok := f.refresh.tokens[hashToken(pair.RefreshToken)]
			if !ok {
				t.Fatal("refresh token hash not stored")
			}
			if stored.TokenHash == pair.RefreshToken {
				t.Error("raw refresh token stored instead of its hash")
			}
			if !stored.ExpiresAt.Equal(fixedNow.Add(RefreshTokenTTL)) {
				t.Errorf("refresh expiry = %v, want %v", stored.ExpiresAt, fixedNow.Add(RefreshTokenTTL))
			}
		})
	}
}

func TestRefresh(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(t *testing.T, f *authFixture, pair TokenPair) string
		wantErr error
	}{
		{"valid token rotates", func(t *testing.T, f *authFixture, pair TokenPair) string {
			return pair.RefreshToken
		}, nil},
		{"unknown token", func(t *testing.T, f *authFixture, pair TokenPair) string {
			return "not-a-real-token"
		}, ErrInvalidRefreshToken},
		{"token already used", func(t *testing.T, f *authFixture, pair TokenPair) string {
			if _, err := f.svc.Refresh(context.Background(), pair.RefreshToken); err != nil {
				t.Fatal(err)
			}
			return pair.RefreshToken
		}, ErrInvalidRefreshToken},
		{"token after logout", func(t *testing.T, f *authFixture, pair TokenPair) string {
			if err := f.svc.Logout(context.Background(), pair.RefreshToken); err != nil {
				t.Fatal(err)
			}
			return pair.RefreshToken
		}, ErrInvalidRefreshToken},
		{"expired token", func(t *testing.T, f *authFixture, pair TokenPair) string {
			f.now = fixedNow.Add(RefreshTokenTTL)
			return pair.RefreshToken
		}, ErrInvalidRefreshToken},
		{"user deleted", func(t *testing.T, f *authFixture, pair TokenPair) string {
			f.users.remove("ana@example.com")
			return pair.RefreshToken
		}, ErrInvalidRefreshToken},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newAuthFixture(t)
			f.register(t, "ana@example.com")
			first := f.login(t, "ana@example.com")
			token := tt.setup(t, f, first)

			pair, err := f.svc.Refresh(context.Background(), token)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Refresh() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if pair.RefreshToken == first.RefreshToken {
				t.Error("refresh token was not rotated")
			}
			if _, ok := f.refresh.tokens[hashToken(first.RefreshToken)]; ok {
				t.Error("old refresh token still stored")
			}
			if _, err := f.svc.ParseAccessToken(pair.AccessToken); err != nil {
				t.Errorf("new access token invalid: %v", err)
			}
		})
	}
}

func TestRefreshPicksUpNewRole(t *testing.T) {
	f := newAuthFixture(t)
	f.register(t, "ana@example.com")
	pair := f.login(t, "ana@example.com")

	u := f.users.users["ana@example.com"]
	u.Role = RoleAdmin
	f.users.users["ana@example.com"] = u

	next, err := f.svc.Refresh(context.Background(), pair.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	actor, err := f.svc.ParseAccessToken(next.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if actor.Role != RoleAdmin {
		t.Errorf("role after refresh = %q, want %q", actor.Role, RoleAdmin)
	}
}

func TestParseAccessToken(t *testing.T) {
	valid := func(sub, role string, iat, exp time.Time) jwt.Claims {
		return Claims{Role: role, RegisteredClaims: jwt.RegisteredClaims{
			Subject: sub, IssuedAt: jwt.NewNumericDate(iat), ExpiresAt: jwt.NewNumericDate(exp),
		}}
	}
	tests := []struct {
		name    string
		token   func(t *testing.T) string
		want    Actor
		wantErr error
	}{
		{"valid", func(t *testing.T) string {
			return signToken(t, jwt.SigningMethodHS256, []byte(testSecret), valid("7", RoleAdmin, fixedNow, fixedNow.Add(TokenTTL)))
		}, Actor{UserID: 7, Role: RoleAdmin}, nil},
		{"expired", func(t *testing.T) string {
			return signToken(t, jwt.SigningMethodHS256, []byte(testSecret), valid("7", RoleUser, fixedNow.Add(-time.Hour), fixedNow.Add(-time.Minute)))
		}, Actor{}, ErrTokenExpired},
		{"wrong secret", func(t *testing.T) string {
			return signToken(t, jwt.SigningMethodHS256, []byte("another-secret-that-is-32-characters!"), valid("7", RoleUser, fixedNow, fixedNow.Add(TokenTTL)))
		}, Actor{}, ErrInvalidToken},
		{"HS512 instead of HS256", func(t *testing.T) string {
			return signToken(t, jwt.SigningMethodHS512, []byte(testSecret), valid("7", RoleUser, fixedNow, fixedNow.Add(TokenTTL)))
		}, Actor{}, ErrInvalidToken},
		{"alg none", func(t *testing.T) string {
			return signToken(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, valid("7", RoleAdmin, fixedNow, fixedNow.Add(TokenTTL)))
		}, Actor{}, ErrInvalidToken},
		{"no exp", func(t *testing.T) string {
			return signToken(t, jwt.SigningMethodHS256, []byte(testSecret), Claims{Role: RoleUser, RegisteredClaims: jwt.RegisteredClaims{Subject: "7"}})
		}, Actor{}, ErrInvalidToken},
		{"subject not a number", func(t *testing.T) string {
			return signToken(t, jwt.SigningMethodHS256, []byte(testSecret), valid("abc", RoleUser, fixedNow, fixedNow.Add(TokenTTL)))
		}, Actor{}, ErrInvalidToken},
		{"subject zero", func(t *testing.T) string {
			return signToken(t, jwt.SigningMethodHS256, []byte(testSecret), valid("0", RoleUser, fixedNow, fixedNow.Add(TokenTTL)))
		}, Actor{}, ErrInvalidToken},
		{"missing role", func(t *testing.T) string {
			return signToken(t, jwt.SigningMethodHS256, []byte(testSecret), valid("7", "", fixedNow, fixedNow.Add(TokenTTL)))
		}, Actor{}, ErrInvalidToken},
		{"garbage", func(t *testing.T) string { return "not.a.jwt" }, Actor{}, ErrInvalidToken},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newAuthFixture(t)
			got, err := f.svc.ParseAccessToken(tt.token(t))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ParseAccessToken() error = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("ParseAccessToken() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestUserService(t *testing.T) {
	f := newAuthFixture(t)
	ana := f.register(t, "ana@example.com")
	f.register(t, "bob@example.com")
	users := NewUserService(f.users)
	ctx := context.Background()

	me, err := users.Me(ctx, Actor{UserID: ana.ID, Role: RoleUser})
	if err != nil || me.Email != "ana@example.com" {
		t.Errorf("Me() = %+v, %v; want ana", me, err)
	}
	if _, err := users.Me(ctx, Actor{UserID: 99, Role: RoleUser}); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("Me() for a deleted user error = %v, want %v", err, ErrInvalidToken)
	}

	list, err := users.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("List() = %d users, %v; want 2", len(list), err)
	}
	if !(Actor{Role: RoleAdmin}).IsAdmin() || (Actor{Role: RoleUser}).IsAdmin() {
		t.Error("IsAdmin() is wrong")
	}
}
