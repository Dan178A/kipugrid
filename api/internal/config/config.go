// Package config centraliza la lectura de variables de entorno y la carga opcional
// de un archivo .env local (nunca versionado).
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/local/kipugrid-api/internal/db"
)

// Config reúne la configuración de la API y de los comandos administrativos.
type Config struct {
	Port           string
	Database       db.Config
	AdminDatabase  db.Config
	SessionTTL     time.Duration
	CookieSecure   bool
	AllowedOrigins []string
	SeedPassword   string
}

// Load lee la configuración del entorno. Antes de leer, intenta cargar un archivo
// .env en el directorio actual o en el directorio padre (para que `cd api && go run`
// funcione con el .env de la raíz del repositorio). Las variables ya definidas en el
// entorno siempre tienen prioridad.
func Load() (Config, error) {
	loadDotEnv(".env", filepath.Join("..", ".env"))

	port := envOr("PORT", "8183")
	if _, err := strconv.Atoi(port); err != nil {
		return Config{}, fmt.Errorf("PORT inválido: %q", port)
	}

	appCfg := db.Config{
		Host:     envOr("KIPU_DB_HOST", "127.0.0.1"),
		Port:     envIntOr("KIPU_DB_PORT", 5435),
		Name:     envOr("KIPU_DB_NAME", "kipugrid"),
		User:     envOr("KIPU_DB_APP_USER", "kipu_app"),
		Password: os.Getenv("KIPU_DB_APP_PASSWORD"),
		SSLMode:  envOr("KIPU_DB_SSLMODE", "disable"),
	}
	if appCfg.Password == "" {
		return Config{}, errors.New("KIPU_DB_APP_PASSWORD es obligatoria")
	}

	adminCfg := db.Config{
		Host:     envOr("KIPU_DB_HOST", "127.0.0.1"),
		Port:     envIntOr("KIPU_DB_PORT", 5435),
		Name:     envOr("KIPU_DB_NAME", "kipugrid"),
		User:     envOr("KIPU_DB_ADMIN_USER", "kipu_owner"),
		Password: os.Getenv("KIPU_DB_ADMIN_PASSWORD"),
		SSLMode:  envOr("KIPU_DB_SSLMODE", "disable"),
	}

	ttlHours := envIntOr("KIPU_SESSION_TTL_HOURS", 168)
	if ttlHours <= 0 {
		return Config{}, errors.New("KIPU_SESSION_TTL_HOURS debe ser mayor que cero")
	}

	origins := []string{}
	for _, origin := range strings.Split(os.Getenv("KIPU_ALLOWED_ORIGINS"), ",") {
		if trimmed := strings.TrimSpace(origin); trimmed != "" {
			origins = append(origins, trimmed)
		}
	}

	return Config{
		Port:           port,
		Database:       appCfg,
		AdminDatabase:  adminCfg,
		SessionTTL:     time.Duration(ttlHours) * time.Hour,
		CookieSecure:   envBoolOr("KIPU_COOKIE_SECURE", false),
		AllowedOrigins: origins,
		SeedPassword:   os.Getenv("KIPU_SEED_PASSWORD"),
	}, nil
}

// MigrationsDir localiza el directorio de migraciones desde el directorio actual
// (funciona tanto desde la raíz del repositorio como desde api/).
func MigrationsDir() (string, error) {
	candidates := []string{
		os.Getenv("KIPU_MIGRATIONS_DIR"),
		"migrations",
		filepath.Join("..", "migrations"),
		filepath.Join("..", "..", "migrations"),
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		info, err := os.Stat(candidate)
		if err == nil && info.IsDir() {
			abs, err := filepath.Abs(candidate)
			if err != nil {
				return "", err
			}
			return abs, nil
		}
	}
	return "", errors.New("no se encontró el directorio de migraciones")
}

// loadDotEnv carga pares KEY=VALUE de los archivos indicados sin sobrescribir
// variables ya presentes en el entorno. Ignora archivos inexistentes.
func loadDotEnv(paths ...string) {
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			key, value, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key = strings.TrimSpace(key)
			value = strings.TrimSpace(value)
			value = strings.Trim(value, `"'`)
			if key == "" {
				continue
			}
			if _, exists := os.LookupEnv(key); !exists {
				_ = os.Setenv(key, value)
			}
		}
		_ = file.Close()
	}
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envIntOr(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func envBoolOr(key string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}
