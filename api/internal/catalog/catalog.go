// Package catalog modela el esquema dinámico (entidades, campos y vistas) que la
// API devuelve al frontend. Todo acceso a datos se ejecuta bajo una transacción de
// tenant, por lo que las políticas RLS limitan las filas a la organización activa.
package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/local/kipugrid-api/internal/query"
)

// ErrNotFound indica que la organización o entidad no existe o no es visible.
var ErrNotFound = errors.New("recurso no encontrado")

// ErrValidation agrupa los rechazos del esquema dinámico.
var ErrValidation = errors.New("definición de entidad inválida")

var (
	fieldKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	slugPattern     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	validDataTypes  = map[string]bool{
		query.TypeText: true, query.TypeNumber: true, query.TypeDate: true,
		query.TypeBoolean: true, query.TypeEnum: true, query.TypeRelation: true,
	}
	// Estas claves son columnas propias de core.record_entry y no pueden usarse
	// como campos del payload: el compilador las interpretaría como columnas base.
	reservedFieldKeys = map[string]bool{"id": true, "created_at": true, "updated_at": true}
)

// Field es un campo del catálogo.
type Field struct {
	ID         uuid.UUID       `json:"id"`
	Key        string          `json:"key"`
	Label      string          `json:"label"`
	DataType   string          `json:"data_type"`
	Config     json.RawMessage `json:"config"`
	OrderIndex int             `json:"order_index"`
}

// FieldConfig es la parte tipada de config_json que usa la API.
type FieldConfig struct {
	Required bool     `json:"required"`
	Options  []string `json:"options"`
}

// ConfigValue decodifica config_json de forma tolerante.
func (f Field) ConfigValue() FieldConfig {
	var cfg FieldConfig
	if len(f.Config) > 0 {
		_ = json.Unmarshal(f.Config, &cfg)
	}
	return cfg
}

// View es una vista configurada sobre una entidad.
type View struct {
	ID     uuid.UUID       `json:"id"`
	Name   string          `json:"name"`
	Kind   string          `json:"kind"`
	Config json.RawMessage `json:"config"`
}

// Entity agrupa campos y vistas de un tipo de registro.
type Entity struct {
	ID     uuid.UUID `json:"id"`
	Slug   string    `json:"slug"`
	Label  string    `json:"label"`
	Icon   string    `json:"icon"`
	Fields []Field   `json:"fields"`
	Views  []View    `json:"views"`
}

// Org describe la organización activa y el rol del usuario en ella.
type Org struct {
	ID   uuid.UUID `json:"-"`
	Slug string    `json:"slug"`
	Name string    `json:"name"`
	Role string    `json:"role"`
}

// Catalog es la respuesta de /orgs/{orgSlug}/catalog.
type Catalog struct {
	Org      Org      `json:"org"`
	Entities []Entity `json:"entities"`
}

// FieldTypes construye el mapa clave→tipo que consume el compilador de consultas.
func (e Entity) FieldTypes() query.FieldTypes {
	types := make(query.FieldTypes, len(e.Fields))
	for _, field := range e.Fields {
		types[field.Key] = field.DataType
	}
	return types
}

// LoadOrganizations devuelve las organizaciones visibles para el usuario.
func LoadOrganizations(ctx context.Context, tx pgx.Tx, userID uuid.UUID) ([]Org, error) {
	rows, err := tx.Query(ctx,
		`SELECT o.id, o.slug, o.name, m.role
		 FROM core.organization o
		 JOIN core.membership m ON m.org_id = o.id
		 WHERE m.user_id = $1
		 ORDER BY o.name`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orgs := make([]Org, 0, 2)
	for rows.Next() {
		var org Org
		if err := rows.Scan(&org.ID, &org.Slug, &org.Name, &org.Role); err != nil {
			return nil, err
		}
		orgs = append(orgs, org)
	}
	return orgs, rows.Err()
}

// LoadOrg resuelve una organización por slug y el rol del usuario en ella.
func LoadOrg(ctx context.Context, tx pgx.Tx, userID uuid.UUID, slug string) (Org, error) {
	var org Org
	err := tx.QueryRow(ctx,
		`SELECT o.id, o.slug, o.name, m.role
		 FROM core.organization o
		 JOIN core.membership m ON m.org_id = o.id
		 WHERE o.slug = $1 AND m.user_id = $2`,
		slug, userID,
	).Scan(&org.ID, &org.Slug, &org.Name, &org.Role)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Org{}, ErrNotFound
		}
		return Org{}, err
	}
	return org, nil
}

// Load devuelve el catálogo completo de una organización.
func Load(ctx context.Context, tx pgx.Tx, userID uuid.UUID, slug string) (*Catalog, error) {
	org, err := LoadOrg(ctx, tx, userID, slug)
	if err != nil {
		return nil, err
	}

	entities, err := loadEntities(ctx, tx, org.ID)
	if err != nil {
		return nil, err
	}
	return &Catalog{Org: org, Entities: entities}, nil
}

// LoadEntity resuelve una entidad por slug dentro de una organización.
func LoadEntity(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, slug string) (*Entity, error) {
	var entity Entity
	err := tx.QueryRow(ctx,
		`SELECT id, slug, label, icon FROM core.entity_def WHERE org_id = $1 AND slug = $2`,
		orgID, slug,
	).Scan(&entity.ID, &entity.Slug, &entity.Label, &entity.Icon)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := loadEntityChildren(ctx, tx, []*Entity{&entity}); err != nil {
		return nil, err
	}
	return &entity, nil
}

func loadEntities(ctx context.Context, tx pgx.Tx, orgID uuid.UUID) ([]Entity, error) {
	rows, err := tx.Query(ctx,
		`SELECT id, slug, label, icon FROM core.entity_def WHERE org_id = $1 ORDER BY label, slug`,
		orgID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entities := make([]Entity, 0, 4)
	for rows.Next() {
		var entity Entity
		if err := rows.Scan(&entity.ID, &entity.Slug, &entity.Label, &entity.Icon); err != nil {
			return nil, err
		}
		entities = append(entities, entity)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(entities) == 0 {
		return entities, nil
	}

	pointers := make([]*Entity, len(entities))
	for i := range entities {
		pointers[i] = &entities[i]
	}
	if err := loadEntityChildren(ctx, tx, pointers); err != nil {
		return nil, err
	}
	return entities, nil
}

func loadEntityChildren(ctx context.Context, tx pgx.Tx, entities []*Entity) error {
	byID := make(map[uuid.UUID]*Entity, len(entities))
	ids := make([]uuid.UUID, 0, len(entities))
	for _, entity := range entities {
		byID[entity.ID] = entity
		ids = append(ids, entity.ID)
		entity.Fields = []Field{}
		entity.Views = []View{}
	}

	fieldRows, err := tx.Query(ctx,
		`SELECT id, entity_id, key, label, data_type, config_json, order_index
		 FROM core.field_def WHERE entity_id = ANY($1)
		 ORDER BY entity_id, order_index, key`,
		ids,
	)
	if err != nil {
		return err
	}
	defer fieldRows.Close()
	for fieldRows.Next() {
		var field Field
		var entityID uuid.UUID
		if err := fieldRows.Scan(&field.ID, &entityID, &field.Key, &field.Label, &field.DataType, &field.Config, &field.OrderIndex); err != nil {
			return err
		}
		if entity := byID[entityID]; entity != nil {
			entity.Fields = append(entity.Fields, field)
		}
	}
	if err := fieldRows.Err(); err != nil {
		return err
	}

	viewRows, err := tx.Query(ctx,
		`SELECT id, entity_id, name, kind, config_json
		 FROM core.view_def WHERE entity_id = ANY($1)
		 ORDER BY entity_id, name`,
		ids,
	)
	if err != nil {
		return err
	}
	defer viewRows.Close()
	for viewRows.Next() {
		var view View
		var entityID uuid.UUID
		if err := viewRows.Scan(&view.ID, &entityID, &view.Name, &view.Kind, &view.Config); err != nil {
			return err
		}
		if entity := byID[entityID]; entity != nil {
			entity.Views = append(entity.Views, view)
		}
	}
	return viewRows.Err()
}

// FieldInput describe un campo al crear o editar una entidad.
type FieldInput struct {
	Key        string          `json:"key"`
	Label      string          `json:"label"`
	DataType   string          `json:"data_type"`
	Config     json.RawMessage `json:"config"`
	OrderIndex int             `json:"order_index"`
}

// EntityInput es el cuerpo de /studio/entities.
type EntityInput struct {
	Slug   string       `json:"slug"`
	Label  string       `json:"label"`
	Icon   string       `json:"icon"`
	Fields []FieldInput `json:"fields"`
}

// UpsertEntity crea o actualiza una entidad y sus campos. La autorización (rol
// admin) se comprueba en la capa HTTP; las políticas RLS la refuerzan en la BD.
func UpsertEntity(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, input EntityInput) (*Entity, error) {
	input.Slug = strings.TrimSpace(input.Slug)
	input.Label = strings.TrimSpace(input.Label)
	input.Icon = strings.TrimSpace(input.Icon)
	if !slugPattern.MatchString(input.Slug) {
		return nil, fmt.Errorf("%w: slug de entidad inválido", ErrValidation)
	}
	if input.Label == "" || len(input.Label) > 120 {
		return nil, fmt.Errorf("%w: etiqueta de entidad inválida", ErrValidation)
	}
	if input.Icon == "" {
		input.Icon = "table"
	}
	if len(input.Icon) > 64 {
		return nil, fmt.Errorf("%w: icono de entidad inválido", ErrValidation)
	}
	if len(input.Fields) > 64 {
		return nil, fmt.Errorf("%w: demasiados campos", ErrValidation)
	}

	seen := map[string]bool{}
	for i := range input.Fields {
		field := &input.Fields[i]
		field.Key = strings.TrimSpace(field.Key)
		field.Label = strings.TrimSpace(field.Label)
		if !fieldKeyPattern.MatchString(field.Key) {
			return nil, fmt.Errorf("%w: clave de campo inválida: %q", ErrValidation, field.Key)
		}
		if reservedFieldKeys[field.Key] {
			return nil, fmt.Errorf("%w: la clave de campo %q está reservada", ErrValidation, field.Key)
		}
		if field.Label == "" || len(field.Label) > 120 {
			return nil, fmt.Errorf("%w: etiqueta de campo inválida para %q", ErrValidation, field.Key)
		}
		if !validDataTypes[field.DataType] {
			return nil, fmt.Errorf("%w: tipo de dato no soportado para %q", ErrValidation, field.Key)
		}
		if len(field.Config) == 0 {
			field.Config = json.RawMessage(`{}`)
		}
		var cfg map[string]any
		if err := json.Unmarshal(field.Config, &cfg); err != nil {
			return nil, fmt.Errorf("%w: config inválida para %q", ErrValidation, field.Key)
		}
		if seen[field.Key] {
			return nil, fmt.Errorf("%w: clave de campo duplicada: %q", ErrValidation, field.Key)
		}
		seen[field.Key] = true
	}

	var entityID uuid.UUID
	err := tx.QueryRow(ctx,
		`INSERT INTO core.entity_def (org_id, slug, label, icon)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (org_id, slug) DO UPDATE SET label = EXCLUDED.label, icon = EXCLUDED.icon
		 RETURNING id`,
		orgID, input.Slug, input.Label, input.Icon,
	).Scan(&entityID)
	if err != nil {
		return nil, err
	}

	for _, field := range input.Fields {
		if _, err := tx.Exec(ctx,
			`INSERT INTO core.field_def (org_id, entity_id, key, label, data_type, config_json, order_index)
			 VALUES ($1, $2, $3, $4, $5, $6, $7)
			 ON CONFLICT (entity_id, key) DO UPDATE
			 SET label = EXCLUDED.label,
			     data_type = EXCLUDED.data_type,
			     config_json = EXCLUDED.config_json,
			     order_index = EXCLUDED.order_index`,
			orgID, entityID, field.Key, field.Label, field.DataType, field.Config, field.OrderIndex,
		); err != nil {
			return nil, err
		}
	}

	return LoadEntity(ctx, tx, orgID, input.Slug)
}
