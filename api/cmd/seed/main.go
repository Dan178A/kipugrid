// Comando de datos de demostración. Crea dos organizaciones sintéticas con
// usuarios, catálogo y filas de ejemplo. Es idempotente y usa el rol de
// administración solo para sembrar: la API en ejecución nunca lo usa.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/local/kipugrid-api/internal/auth"
	"github.com/local/kipugrid-api/internal/config"
	"github.com/local/kipugrid-api/internal/db"
)

type seedField struct {
	Key      string
	Label    string
	DataType string
	Config   map[string]any
	Order    int
}

type seedEntity struct {
	Slug   string
	Label  string
	Icon   string
	Fields []seedField
	Rows   []map[string]any
}

type seedOrg struct {
	Slug    string
	Name    string
	Members map[string]string // email → rol
	Entity  seedEntity
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("configuración inválida", "error", err)
		os.Exit(1)
	}
	if cfg.SeedPassword == "" {
		logger.Error("KIPU_SEED_PASSWORD es obligatoria para sembrar datos de demostración")
		os.Exit(1)
	}
	if cfg.AdminDatabase.Password == "" {
		logger.Error("KIPU_DB_ADMIN_PASSWORD es obligatoria para sembrar datos")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	passwordHash, err := auth.HashPassword(cfg.SeedPassword)
	if err != nil {
		logger.Error("no se pudo hashear la contraseña de demostración", "error", err)
		os.Exit(1)
	}

	conn, err := db.Connect(ctx, cfg.AdminDatabase)
	if err != nil {
		logger.Error("no se pudo conectar como administrador", "error", err)
		os.Exit(1)
	}
	defer conn.Close(context.Background())

	orgs := []seedOrg{
		{
			Slug: "andes-salud",
			Name: "Andes Salud",
			Members: map[string]string{
				"ana@kipugrid.test":    "admin",
				"bruno@kipugrid.test":  "editor",
				"viewer@kipugrid.test": "viewer",
			},
			Entity: seedEntity{
				Slug:  "pacientes",
				Label: "Pacientes",
				Icon:  "users",
				Fields: []seedField{
					{Key: "nombre", Label: "Nombre", DataType: "text", Config: map[string]any{"required": true}},
					{Key: "edad", Label: "Edad", DataType: "number", Order: 1},
					{Key: "contacto", Label: "Contacto", DataType: "text", Order: 2},
					{Key: "fecha_ingreso", Label: "Fecha de ingreso", DataType: "date", Order: 3},
					{Key: "activo", Label: "Activo", DataType: "boolean", Order: 4},
					{Key: "prioridad", Label: "Prioridad", DataType: "enum", Config: map[string]any{"options": []string{"baja", "media", "alta"}}, Order: 5},
					{Key: "notas", Label: "Notas", DataType: "text", Order: 6},
				},
				Rows: []map[string]any{
					{"nombre": "Lucía Fernández", "edad": 34, "contacto": "lucia@example.test", "fecha_ingreso": "2026-01-12", "activo": true, "prioridad": "media", "notas": "Control anual"},
					{"nombre": "Mateo Rivas", "edad": 51, "contacto": "mateo@example.test", "fecha_ingreso": "2026-02-03", "activo": true, "prioridad": "alta", "notas": "Seguimiento semanal"},
					{"nombre": "Sofía Duarte", "edad": 27, "contacto": "sofia@example.test", "fecha_ingreso": "2026-02-18", "activo": false, "prioridad": "baja", "notas": "Alta voluntaria"},
					{"nombre": "Tomás Ibarra", "edad": 42, "contacto": "tomas@example.test", "fecha_ingreso": "2026-03-01", "activo": true, "prioridad": "media", "notas": ""},
				},
			},
		},
		{
			Slug: "taller-norte",
			Name: "Taller Norte",
			Members: map[string]string{
				"carla@kipugrid.test": "admin",
			},
			Entity: seedEntity{
				Slug:  "ordenes",
				Label: "Órdenes de trabajo",
				Icon:  "wrench",
				Fields: []seedField{
					{Key: "cliente", Label: "Cliente", DataType: "text", Config: map[string]any{"required": true}},
					{Key: "vehiculo", Label: "Vehículo", DataType: "text", Order: 1},
					{Key: "monto", Label: "Monto", DataType: "number", Order: 2},
					{Key: "fecha_entrega", Label: "Fecha de entrega", DataType: "date", Order: 3},
					{Key: "entregado", Label: "Entregado", DataType: "boolean", Order: 4},
					{Key: "estado", Label: "Estado", DataType: "enum", Config: map[string]any{"options": []string{"ingresado", "en_proceso", "listo"}}, Order: 5},
					{Key: "observaciones", Label: "Observaciones", DataType: "text", Order: 6},
				},
				Rows: []map[string]any{
					{"cliente": "Distribuidora Sur", "vehiculo": "Camión 3", "monto": 1250000, "fecha_entrega": "2026-03-10", "entregado": false, "estado": "en_proceso", "observaciones": "Cambio de frenos"},
					{"cliente": "Marina Pérez", "vehiculo": "Sedán", "monto": 340000, "fecha_entrega": "2026-03-06", "entregado": true, "estado": "listo", "observaciones": ""},
					{"cliente": "Constructora Alfa", "vehiculo": "Camioneta", "monto": 780000, "fecha_entrega": "2026-03-15", "entregado": false, "estado": "ingresado", "observaciones": "Diagnóstico pendiente"},
				},
			},
		},
	}

	for _, org := range orgs {
		if err := seedOrganization(ctx, conn, org, passwordHash); err != nil {
			logger.Error("fallo al sembrar organización", "org", org.Slug, "error", err)
			os.Exit(1)
		}
		logger.Info("organización sembrada", "slug", org.Slug, "entidad", org.Entity.Slug)
	}
	logger.Info("datos de demostración listos", "usuarios", "ana@kipugrid.test, bruno@kipugrid.test, viewer@kipugrid.test, carla@kipugrid.test")
}

func seedOrganization(ctx context.Context, conn *pgx.Conn, org seedOrg, passwordHash string) error {
	var orgID uuid.UUID
	if err := conn.QueryRow(ctx,
		`INSERT INTO core.organization (slug, name) VALUES ($1, $2)
		 ON CONFLICT (slug) DO UPDATE SET name = EXCLUDED.name
		 RETURNING id`,
		org.Slug, org.Name,
	).Scan(&orgID); err != nil {
		return err
	}

	for email, role := range org.Members {
		displayName := displayNameFor(email)
		var userID uuid.UUID
		if err := conn.QueryRow(ctx,
			`INSERT INTO core.user_account (email, display_name, password_hash)
			 VALUES ($1, $2, $3)
			 ON CONFLICT (email) DO UPDATE
			 SET display_name = EXCLUDED.display_name,
			     password_hash = EXCLUDED.password_hash,
			     is_active = true
			 RETURNING id`,
			email, displayName, passwordHash,
		).Scan(&userID); err != nil {
			return err
		}
		if _, err := conn.Exec(ctx,
			`INSERT INTO core.membership (user_id, org_id, role) VALUES ($1, $2, $3)
			 ON CONFLICT (user_id, org_id) DO UPDATE SET role = EXCLUDED.role`,
			userID, orgID, role,
		); err != nil {
			return err
		}
	}

	entity := org.Entity
	var entityID uuid.UUID
	if err := conn.QueryRow(ctx,
		`INSERT INTO core.entity_def (org_id, slug, label, icon)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (org_id, slug) DO UPDATE SET label = EXCLUDED.label, icon = EXCLUDED.icon
		 RETURNING id`,
		orgID, entity.Slug, entity.Label, entity.Icon,
	).Scan(&entityID); err != nil {
		return err
	}

	for _, field := range entity.Fields {
		configBytes, err := json.Marshal(field.Config)
		if err != nil {
			return err
		}
		if field.Config == nil {
			configBytes = []byte(`{}`)
		}
		if _, err := conn.Exec(ctx,
			`INSERT INTO core.field_def (org_id, entity_id, key, label, data_type, config_json, order_index)
			 VALUES ($1, $2, $3, $4, $5, $6, $7)
			 ON CONFLICT (entity_id, key) DO UPDATE
			 SET label = EXCLUDED.label,
			     data_type = EXCLUDED.data_type,
			     config_json = EXCLUDED.config_json,
			     order_index = EXCLUDED.order_index`,
			orgID, entityID, field.Key, field.Label, field.DataType, configBytes, field.Order,
		); err != nil {
			return err
		}
	}

	viewConfig, err := json.Marshal(map[string]any{"columns": columnKeys(entity.Fields)})
	if err != nil {
		return err
	}
	if _, err := conn.Exec(ctx,
		`INSERT INTO core.view_def (org_id, entity_id, name, kind, config_json)
		 VALUES ($1, $2, $3, 'grid', $4)
		 ON CONFLICT (entity_id, name) DO UPDATE SET kind = 'grid', config_json = EXCLUDED.config_json`,
		orgID, entityID, entity.Label, viewConfig,
	); err != nil {
		return err
	}

	var existing int
	if err := conn.QueryRow(ctx,
		"SELECT count(*) FROM core.record_entry WHERE org_id = $1 AND entity_id = $2",
		orgID, entityID,
	).Scan(&existing); err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}
	for _, row := range entity.Rows {
		payload, err := json.Marshal(row)
		if err != nil {
			return err
		}
		if _, err := conn.Exec(ctx,
			"INSERT INTO core.record_entry (org_id, entity_id, payload) VALUES ($1, $2, $3)",
			orgID, entityID, payload,
		); err != nil {
			return err
		}
	}
	return nil
}

func columnKeys(fields []seedField) []string {
	keys := make([]string, 0, len(fields))
	for _, field := range fields {
		keys = append(keys, field.Key)
	}
	return keys
}

func displayNameFor(email string) string {
	if email == "" {
		return ""
	}
	name := email
	for i, r := range email {
		if r == '@' {
			name = email[:i]
			break
		}
	}
	if name == "" {
		return email
	}
	return strings.ToUpper(name[:1]) + name[1:]
}
