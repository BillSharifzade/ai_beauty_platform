package service

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/auth"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const uniqueViolation = "23505"

func (s *Service) Register(ctx context.Context, req dto.RegisterRequest) (*dto.AuthResponse, error) {
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	phone, err := auth.NormalisePhone(req.Phone)
	if err != nil {
		return nil, apperr.Validation("проверьте данные", map[string]string{"phone": err.Error()})
	}

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		if errors.Is(err, auth.ErrPasswordTooWeak) {
			return nil, apperr.Validation("проверьте данные", map[string]string{"password": err.Error()})
		}
		return nil, apperr.Internal("failed to hash password", err)
	}

	user, err := s.store.CreateUser(ctx, sqlc.CreateUserParams{
		Phone:        phone,
		PasswordHash: hash,
		Name:         strings.TrimSpace(req.Name),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
			return nil, apperr.Validation("проверьте данные", map[string]string{
				"phone": "этот номер уже зарегистрирован",
			})
		}
		return nil, apperr.Internal("failed to create user", err)
	}

	return s.issue(dto.User{
		ID:        user.ID,
		Phone:     user.Phone,
		Name:      user.Name,
		Role:      dto.UserRole(user.Role),
		CreatedAt: user.CreatedAt.Time.Format(time.RFC3339),
	})
}

func (s *Service) Login(ctx context.Context, req dto.LoginRequest) (*dto.AuthResponse, error) {
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	phone, err := auth.NormalisePhone(req.Phone)
	if err != nil {
		return nil, apperr.Unauthorized(auth.ErrInvalidCredentials.Error())
	}

	user, err := s.store.GetUserByPhone(ctx, phone)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.Unauthorized(auth.ErrInvalidCredentials.Error())
		}
		return nil, apperr.Internal("failed to read user", err)
	}

	if err := auth.CheckPassword(user.PasswordHash, req.Password); err != nil {
		return nil, apperr.Unauthorized(auth.ErrInvalidCredentials.Error())
	}

	return s.issue(dto.User{
		ID:        user.ID,
		Phone:     user.Phone,
		Name:      user.Name,
		Role:      dto.UserRole(user.Role),
		CreatedAt: user.CreatedAt.Time.Format(time.RFC3339),
	})
}

func (s *Service) CurrentUser(ctx context.Context, userID int64) (*dto.User, error) {
	user, err := s.store.GetUser(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.Unauthorized("сессия истекла")
		}
		return nil, apperr.Internal("failed to read user", err)
	}

	return &dto.User{
		ID:        user.ID,
		Phone:     user.Phone,
		Name:      user.Name,
		Role:      dto.UserRole(user.Role),
		CreatedAt: user.CreatedAt.Time.Format(time.RFC3339),
	}, nil
}

// UserRole reads the account's current role. Authorisation calls this on every
// request rather than trusting a claim baked into the token.
func (s *Service) UserRole(ctx context.Context, userID int64) (dto.UserRole, error) {
	user, err := s.store.GetUser(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", apperr.Unauthorized("сессия истекла")
		}
		return "", apperr.Internal("failed to read user", err)
	}
	return dto.UserRole(user.Role), nil
}

func (s *Service) VerifyToken(raw string) (int64, error) {
	userID, err := s.issuer.Verify(raw)
	if err != nil {
		return 0, apperr.Unauthorized("требуется вход")
	}
	return userID, nil
}

func (s *Service) issue(user dto.User) (*dto.AuthResponse, error) {
	token, expiresAt, err := s.issuer.Issue(user.ID)
	if err != nil {
		return nil, apperr.Internal("failed to issue token", err)
	}

	return &dto.AuthResponse{
		User:      user,
		Token:     token,
		ExpiresAt: expiresAt.Format(time.RFC3339),
	}, nil
}
