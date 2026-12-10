// Comando de migración: crea el rol de aplicación y aplica migrations/*.sql con el
// rol de administración. Es idempotente.
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/local/kipugrid-api/internal/config"
	"github.com/local/kipugrid-api/internal/db"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("configuración inválida", "error", err)
		os.Exit(1)
	}
	migrationsDir, err := config.MigrationsDir()
	if err != nil {
		logger.Error("no se encontró el directorio de migraciones", "error", err)
		os.Exit(1)
	}
	if cfg.AdminDatabase.Password == "" {
		logger.Error("KIPU_DB_ADMIN_PASSWORD es obligatoria para aplicar migraciones")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if err := db.ApplyMigrations(ctx, cfg.AdminDatabase, cfg.Database.User, cfg.Database.Password, migrationsDir); err != nil {
		logger.Error("fallo al aplicar migraciones", "error", err)
		os.Exit(1)
	}
	logger.Info("migraciones aplicadas", "directorio", migrationsDir)
}
