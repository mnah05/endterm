-- name: CreateUser :one
INSERT INTO users (
  name,
  email,
  password,
  role
) VALUES (
  $1, $2, $3, $4
)
RETURNING
  id,
  name,
  email,
  role,
  created_at,
  updated_at;

-- name: EmailExists :one
SELECT EXISTS (
  SELECT 1
  FROM users
  WHERE LOWER(email) = LOWER($1)
);

-- name: GetUserByEmail :one
SELECT
  id,
  name,
  email,
  password,
  role
FROM users
WHERE LOWER(email) = LOWER($1);

-- name: GetUserByID :one
SELECT
  id,
  name,
  email,
  role
FROM users
WHERE id = $1;
