package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/namansahu2606/notes-api/internal/model"
	"github.com/namansahu2606/notes-api/pkg/apperror"
	"golang.org/x/crypto/bcrypt"
)

const (
	BcryptCost        = 12
	TokenTTL          = 15 * time.Minute
	RefreshTokenTTL   = 7 * 24 * time.Hour
	minPasswordLength = 8
)

var (
	ErrEmailTaken          = &apperror.AppError{Code: apperror.CodeEmailTaken, Message: "Email is already registered"}
	ErrInvalidCredentials  = &apperror.AppError{Code: apperror.CodeInvalidCredentials, Message: "Invalid email or password"}
	ErrMissingToken        = apperror.Unauthorized("Authorization header must be: Bearer <token>")
	ErrInvalidToken        = apperror.Unauthorized("Token is invalid")
	ErrTokenExpired        = apperror.Unauthorized("Token is expired")
	ErrInvalidRefreshToken = apperror.Unauthorized("Refresh token is invalid or expired")
)

type UserRepository interface {
	Create(ctx context.Context, u model.User) (model.User, error)
	FindByEmail(ctx context.Context, email string) (model.User, error)
	FindByID(ctx context.Context, id uint) (model.User, error)
	List(ctx context.Context) ([]model.User, error)
}

type RefreshTokenRepository interface {
	Create(ctx context.Context, t model.RefreshToken) error
	Consume(ctx context.Context, hash string) (model.RefreshToken, error)
	Delete(ctx context.Context, hash string) error
}

type Claims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}

type TokenPair struct {
	AccessToken  string
	RefreshToken string
}

type AuthService struct {
	users      UserRepository
	refresh    RefreshTokenRepository
	secret     []byte
	bcryptCost int
	now        func() time.Time
	dummyHash  []byte
}

func NewAuthService(users UserRepository, refresh RefreshTokenRepository, secret string, bcryptCost int) *AuthService {
	dummy, _ := bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), bcryptCost)
	return &AuthService{
		users:      users,
		refresh:    refresh,
		secret:     []byte(secret),
		bcryptCost: bcryptCost,
		now:        time.Now,
		dummyHash:  dummy,
	}
}

func (s *AuthService) Register(ctx context.Context, email, password string) (model.User, error) {
	email = normalizeEmail(email)
	if email == "" {
		return model.User{}, apperror.Validation("Request body is invalid", map[string]string{"email": "is required"})
	}
	if len(password) < minPasswordLength {
		return model.User{}, apperror.Validation("Request body is invalid", map[string]string{"password": "must be at least 8 characters"})
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.bcryptCost)
	if err != nil {
		return model.User{}, err
	}

	user, err := s.users.Create(ctx, model.User{Email: email, PasswordHash: string(hash), Role: RoleUser})
	if errors.Is(err, model.ErrDuplicateEmail) {
		return model.User{}, ErrEmailTaken
	}
	return user, err
}

func (s *AuthService) Login(ctx context.Context, email, password string) (TokenPair, error) {
	user, err := s.users.FindByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, model.ErrUserNotFound) {
		bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return TokenPair{}, ErrInvalidCredentials
	}
	if err != nil {
		return TokenPair{}, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return TokenPair{}, ErrInvalidCredentials
	}
	return s.issueTokens(ctx, user)
}

func (s *AuthService) Refresh(ctx context.Context, refreshToken string) (TokenPair, error) {
	stored, err := s.refresh.Consume(ctx, hashToken(refreshToken))
	if errors.Is(err, model.ErrRefreshTokenNotFound) {
		return TokenPair{}, ErrInvalidRefreshToken
	}
	if err != nil {
		return TokenPair{}, err
	}
	if !s.now().Before(stored.ExpiresAt) {
		return TokenPair{}, ErrInvalidRefreshToken
	}

	user, err := s.users.FindByID(ctx, stored.UserID)
	if errors.Is(err, model.ErrUserNotFound) {
		return TokenPair{}, ErrInvalidRefreshToken
	}
	if err != nil {
		return TokenPair{}, err
	}
	return s.issueTokens(ctx, user)
}

func (s *AuthService) Logout(ctx context.Context, refreshToken string) error {
	return s.refresh.Delete(ctx, hashToken(refreshToken))
}

func (s *AuthService) ParseAccessToken(raw string) (Actor, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) {
		return s.secret, nil
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(s.now),
	)
	if errors.Is(err, jwt.ErrTokenExpired) {
		return Actor{}, ErrTokenExpired
	}
	if err != nil {
		return Actor{}, ErrInvalidToken
	}

	id, err := strconv.ParseUint(claims.Subject, 10, 64)
	if err != nil || id == 0 || claims.Role == "" {
		return Actor{}, ErrInvalidToken
	}
	return Actor{UserID: uint(id), Role: claims.Role}, nil
}

func (s *AuthService) issueTokens(ctx context.Context, user model.User) (TokenPair, error) {
	now := s.now()
	claims := Claims{
		Role: user.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatUint(uint64(user.ID), 10),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(TokenTTL)),
		},
	}
	access, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if err != nil {
		return TokenPair{}, err
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return TokenPair{}, err
	}
	refresh := base64.RawURLEncoding.EncodeToString(raw)
	err = s.refresh.Create(ctx, model.RefreshToken{
		UserID:    user.ID,
		TokenHash: hashToken(refresh),
		ExpiresAt: now.Add(RefreshTokenTTL),
	})
	if err != nil {
		return TokenPair{}, err
	}
	return TokenPair{AccessToken: access, RefreshToken: refresh}, nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
