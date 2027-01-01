DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_roles WHERE rolname = 'tessera_migrator'
  ) THEN
    CREATE ROLE tessera_migrator LOGIN PASSWORD 'local_migrate' 
      NOSUPERUSER NOCREATEDB NOCREATEROLE BYPASSRLS;
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM pg_roles WHERE rolname = 'tessera_app'
  ) THEN
      CREATE ROLE tessera_app LOGIN PASSWORD 'local_app'
        NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
  END IF;
END;
$$;

REVOKE CREATE ON SCHEMA public FROM PUBLIC;
REVOKE CREATE ON SCHEMA public FROM tessera_app;

GRANT CONNECT ON DATABASE tessera TO tessera_migrator, tessera_app;

GRANT USAGE, CREATE ON SCHEMA public to tessera_migrator;
GRANT USAGE ON SCHEMA public to tessera_app;

-- SELECT rolname, rolsuper, rolbypassrls,
-- has_schema_privilege(rolname, 'public', 'CREATE') AS ddl
-- FROM pg_roles
-- WHERE rolname IN ('tessera_app', 'tessera_migrator')
-- ORDER BY rolname;