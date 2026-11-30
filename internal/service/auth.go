package service

import (
	"context"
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
	minPasswordLength = 8
	defaultRole       = "user"
)

var (
	ErrEmailTaken         = &apperror.AppError{Code: apperror.CodeEmailTaken, Message: "Email is already registered"}
	ErrInvalidCredentials = &apperror.AppError{Code: apperror.CodeInvalidCredentials, Message: "Invalid email or password"}
)

type UserRepository interface {
	Create(ctx context.Context, u model.User) (model.User, error)
	FindByEmail(ctx context.Context, email string) (model.User, error)
}

type Claims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}

type AuthService struct {
	users     UserRepository
	secret    []byte
	now       func() time.Time
	dummyHash []byte
}

func NewAuthService(users UserRepository, secret string) *AuthService {
	dummy, _ := bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), BcryptCost)
	return &AuthService{users: users, secret: []byte(secret), now: time.Now, dummyHash: dummy}
}

func (s *AuthService) Register(ctx context.Context, email, password string) (model.User, error) {
	email = normalizeEmail(email)
	if email == "" {
		return model.User{}, apperror.Validation("Request body is invalid", map[string]string{"email": "is required"})
	}
	if len(password) < minPasswordLength {
		return model.User{}, apperror.Validation("Request body is invalid", map[string]string{"password": "must be at least 8 characters"})
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
	if err != nil {
		return model.User{}, err
	}

	user, err := s.users.Create(ctx, model.User{Email: email, PasswordHash: string(hash), Role: defaultRole})
	if errors.Is(err, model.ErrDuplicateEmail) {
		return model.User{}, ErrEmailTaken
	}
	return user, err
}

func (s *AuthService) Login(ctx context.Context, email, password string) (string, error) {
	user, err := s.users.FindByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, model.ErrUserNotFound) {
		bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return "", ErrInvalidCredentials
	}
	if err != nil {
		return "", err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return "", ErrInvalidCredentials
	}

	now := s.now()
	claims := Claims{
		Role: user.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatUint(uint64(user.ID), 10),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(TokenTTL)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
