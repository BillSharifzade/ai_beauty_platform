package middleware

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/dto"
	"context"
	"net/http"
	"slices"
)

const roleKey contextKey = "user_role"

// RoleReader returns the account's current role. It is an interface so the
// middleware depends on the check, not on the service.
type RoleReader interface {
	UserRole(ctx context.Context, userID int64) (dto.UserRole, error)
}

// RequireRole rejects a request whose account does not hold one of the allowed
// roles. It must run after Auth, which puts the user id into the context.
//
// The role is read from the database on every request on purpose: session
// tokens last 30 days, so a role copied into a token would outlive the change.
func RequireRole(
	reader RoleReader,
	onError func(http.ResponseWriter, *http.Request, error),
	allowed ...dto.UserRole,
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			userID := UserID(r.Context())
			if userID == 0 {
				onError(w, r, errUnauthorized)
				return
			}

			role, err := reader.UserRole(r.Context(), userID)
			if err != nil {
				onError(w, r, err)
				return
			}

			if !slices.Contains(allowed, role) {
				onError(w, r, apperr.Forbidden("недостаточно прав"))
				return
			}

			next.ServeHTTP(w, r.WithContext(WithRole(r.Context(), role)))
		})
	}
}

func WithRole(ctx context.Context, role dto.UserRole) context.Context {
	return context.WithValue(ctx, roleKey, role)
}

func Role(ctx context.Context) dto.UserRole {
	role, _ := ctx.Value(roleKey).(dto.UserRole)
	return role
}
