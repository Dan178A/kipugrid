package db

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ApplyMigrations crea (si falta) el rol de aplicación y aplica, en orden
// alfabético, todos los archivos .sql del directorio indicado. Se conecta con el
// rol de administración: el rol de aplicación nunca puede aplicar DDL.
//
// Cada archivo se ejecuta dentro de una única transacción y se usa un bloqueo
// asesor para que dos procesos no apliquen migraciones a la vez.
func ApplyMigrations(ctx context.Context, adminCfg Config, appUser, appPassword, migrationsDir string) error {
	if strings.TrimSpace(appUser) == "" {
		return fmt.Errorf("el rol de aplicación es obligatorio")
	}
	if appPassword == "" {
		return fmt.Errorf("la contraseña del rol de aplicación es obligatoria")
	}

	conn, err := Connect(ctx, adminCfg)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock(hashtext('kipugrid_migrations'))"); err != nil {
		return fmt.Errorf("adquirir bloqueo de migraciones: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock(hashtext('kipugrid_migrations'))")
	}()

	if err := ensureAppRole(ctx, conn, appUser, appPassword); err != nil {
		return err
	}

	files, err := migrationFiles(migrationsDir)
	if err != nil {
		return err
	}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("leer migración %s: %w", filepath.Base(file), err)
		}
		if err := applyOne(ctx, conn, string(content)); err != nil {
			return fmt.Errorf("aplicar migración %s: %w", filepath.Base(file), err)
		}
	}
	return nil
}

func applyOne(ctx context.Context, conn *pgx.Conn, sql string) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, sql); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ensureAppRole crea el rol kipu_app o corrige sus atributos y contraseña. Se usa
// format(%I, %L) para citar nombre y clave de forma segura: PostgreSQL no admite
// parámetros en sentencias DDL/utility.
func ensureAppRole(ctx context.Context, conn *pgx.Conn, role, password string) error {
	var exists bool
	if err := conn.QueryRow(ctx,
		"SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_roles WHERE rolname = $1)",
		role,
	).Scan(&exists); err != nil {
		return fmt.Errorf("comprobar rol de aplicación: %w", err)
	}

	var stmt string
	if err := conn.QueryRow(ctx,
		`SELECT format(
			CASE WHEN $3::boolean THEN
				'CREATE ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L'
			ELSE
				'ALTER ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L'
			END, $1::text, $2::text)`,
		role, password, !exists,
	).Scan(&stmt); err != nil {
		return fmt.Errorf("construir sentencia del rol de aplicación: %w", err)
	}
	if _, err := conn.Exec(ctx, stmt); err != nil {
		return fmt.Errorf("configurar rol de aplicación: %w", err)
	}
	return nil
}

func migrationFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("leer directorio de migraciones %s: %w", dir, err)
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".sql") {
			continue
		}
		files = append(files, filepath.Join(dir, entry.Name()))
	}
	sort.Strings(files)
	return files, nil
}
