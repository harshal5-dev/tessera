
CREATE TABLE public.users (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email text NOT NULL CHECK (char_length(email) BETWEEN 3 AND 254),
  password_hash text,
  full_name text NOT NULL CHECK (char_length(full_name) BETWEEN 1 AND 100),
  avatar_url text,
  email_verified_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX idx_users_email_lower ON public.users (lower(email));

ALTER TABLE public.users ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.users FORCE ROW LEVEL SECURITY;

CREATE POLICY user_self ON public.users FOR ALL TO tessera_app 
  USING (
    id = (
      SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid
    )
  )
  WITH CHECK (
    id = (
      SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid
    )
  );

GRANT SELECT (id, email, full_name),
      INSERT (id, email, full_name),
      UPDATE (full_name, updated_at)
ON public.users TO tessera_app;

---- create above / drop below ----
DROP TABLE public.users;