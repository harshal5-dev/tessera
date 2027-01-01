package config

type DatabaseConfig struct {
	URL string `env:"DATABASE_URL"`
}

const localDatabaseURL = "postgres://tessera_app:local_app@127.0.0.1:55432/tessera?sslmode=disable"
