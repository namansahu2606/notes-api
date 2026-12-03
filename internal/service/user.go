package service

import (
	"context"
	"errors"

	"github.com/namansahu2606/notes-api/internal/model"
)

const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

type Actor struct {
	UserID uint
	Role   string
}

func (a Actor) IsAdmin() bool {
	return a.Role == RoleAdmin
}

type UserService struct {
	users UserRepository
}

func NewUserService(users UserRepository) *UserService {
	return &UserService{users: users}
}

func (s *UserService) Me(ctx context.Context, actor Actor) (model.User, error) {
	user, err := s.users.FindByID(ctx, actor.UserID)
	if errors.Is(err, model.ErrUserNotFound) {
		return model.User{}, ErrInvalidToken
	}
	return user, err
}

func (s *UserService) List(ctx context.Context) ([]model.User, error) {
	return s.users.List(ctx)
}
