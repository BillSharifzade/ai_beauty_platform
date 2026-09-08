package dto

type RegisterRequest struct {
	Phone    string `json:"phone"    validate:"required,min=9,max=20"`
	Password string `json:"password" validate:"required,min=6,max=72"`
	Name     string `json:"name,omitempty" validate:"omitempty,max=100"`
}

type LoginRequest struct {
	Phone    string `json:"phone"    validate:"required,min=9,max=20"`
	Password string `json:"password" validate:"required,min=1,max=72"`
}

// UserRole decides what a signed-in account may do. It is deliberately not
// carried in the token: tokens live for 30 days, so a demoted admin would stay
// an admin for a month. Every check reads the current value from the database.
type UserRole string

const (
	RoleCustomer   UserRole = "customer"
	RoleAdmin      UserRole = "admin"
	RoleSuperadmin UserRole = "superadmin"
)

type User struct {
	ID        int64    `json:"id"`
	Phone     string   `json:"phone"`
	Name      string   `json:"name,omitempty"`
	Role      UserRole `json:"role"`
	CreatedAt string   `json:"created_at"`
}

type AuthResponse struct {
	User      User   `json:"user"`
	Token     string `json:"token"`
	ExpiresAt string `json:"expires_at"`
}
