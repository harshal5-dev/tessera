-- name: CreateUser :one
INSERT INTO public.users (id, email, full_name)
VALUES ($1, $2, $3) RETURNING id;

-- name: RenameUser :execrows
UPDATE public.users
SET full_name = $1, updated_at = now()
WHERE id = $2;

-- name: GetProfile :one
SELECT id, email, full_name
FROM public.users
WHERE id = $1;