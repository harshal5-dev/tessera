package config

import "strconv"

const (
	EnvDevelopment = "development"
	EnvProduction  = "production"
)

type Config struct {
	App  AppConfig
	HTTP HTTPConfig
}

type AppConfig struct {
	Env      string `env:"APP_ENV" envDefault:"development"`
	Name     string `env:"APP_NAME,required,notEmpty"`
	LogLevel string `env:"APP_LOG_LEVEL" envDefault:"info"`
}

type HTTPConfig struct {
	Port int `env:"PORT" envDefault:"8080"`
}

func (h HTTPConfig) Addr() string {
	return ":" + strconv.Itoa(h.Port)
}
