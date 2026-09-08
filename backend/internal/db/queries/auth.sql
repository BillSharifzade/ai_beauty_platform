-- name: CreateUser :one
INSERT INTO users (phone, password_hash, name)
VALUES (@phone::text, @password_hash::text, @name::text)
RETURNING id, phone, name, role, created_at;

-- name: GetUserByPhone :one
SELECT id, phone, password_hash, name, role, created_at
FROM users
WHERE phone = @phone::text;

-- name: GetUser :one
SELECT id, phone, name, role, created_at
FROM users
WHERE id = @id::bigint;
