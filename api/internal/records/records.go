// Package records implementa la lectura keyset y la escritura validada de filas
// genéricas. La validación usa el catálogo (core.field_def); el aislamiento lo
// impone PostgreSQL mediante RLS.
package records

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/local/kipugrid-api/internal/catalog"
	"github.com/local/kipugrid-api/internal/query"
)

var (
	// ErrNotFound indica que la fila no existe o no es visible.
	ErrNotFound = errors.New("fila no encontrada")
	// ErrValidation agrupa los errores de payload contra el catálogo.
	ErrValidation = errors.New("payload inválido")
)

// Row es una fila genérica ya materializada.
type Row struct {
	ID        uuid.UUID      `json:"id"`
	Payload   map[string]any `json:"payload"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// Page es una página keyset.
type Page struct {
	Rows       []Row  `json:"rows"`
	NextCursor string `json:"next_cursor,omitempty"`
}

// List ejecuta una consulta compilada y devuelve como máximo q.Limit filas.
func List(ctx context.Context, tx pgx.Tx, orgID, entityID uuid.UUID, entity catalog.Entity, q query.Query) (Page, error) {
	compiled, err := query.Compile(orgID, entityID, entity.FieldTypes(), q)
	if err != nil {
		return Page{}, err
	}
	limit := q.Limit
	if limit == 0 {
		limit = query.DefaultLimit
	}

	rows, err := tx.Query(ctx, compiled.SQL, compiled.Args...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()

	result := Page{Rows: make([]Row, 0, limit)}
	var lastSortValues []*string
	var lastID uuid.UUID
	hasMore := false
	for rows.Next() {
		var (
			row     Row
			payload []byte
		)
		sortValues := make([]*string, len(compiled.Sort))
		dest := make([]any, 0, 4+len(sortValues))
		dest = append(dest, &row.ID, &payload, &row.CreatedAt, &row.UpdatedAt)
		for i := range sortValues {
			dest = append(dest, &sortValues[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return Page{}, err
		}
		if len(result.Rows) >= limit {
			// Fila extra: solo confirma que existe una página siguiente.
			hasMore = true
			continue
		}
		if err := json.Unmarshal(payload, &row.Payload); err != nil {
			return Page{}, fmt.Errorf("decodificar payload de la fila %s: %w", row.ID, err)
		}
		result.Rows = append(result.Rows, row)
		lastSortValues = sortValues
		lastID = row.ID
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}

	if result.Rows == nil {
		result.Rows = []Row{}
	}
	// El cursor apunta a la última fila entregada, nunca a la extra.
	if hasMore && len(lastSortValues) > 0 {
		result.NextCursor = query.EncodeCursor(lastSortValues, lastID)
	}
	return result, nil
}

// Insert valida el payload contra el catálogo e inserta la fila.
func Insert(ctx context.Context, tx pgx.Tx, orgID, entityID, userID uuid.UUID, entity catalog.Entity, payload map[string]any) (Row, error) {
	if payload == nil {
		payload = map[string]any{}
	}
	if err := ValidatePayload(payload, entity.Fields, false); err != nil {
		return Row{}, err
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return Row{}, fmt.Errorf("%w: no se pudo serializar el payload", ErrValidation)
	}
	if len(encoded) > 256*1024 {
		return Row{}, fmt.Errorf("%w: el payload supera 256 KiB", ErrValidation)
	}

	var (
		row     Row
		rawJSON []byte
	)
	err = tx.QueryRow(ctx,
		`INSERT INTO core.record_entry (org_id, entity_id, payload, created_by)
		 VALUES ($1, $2, $3, $4)
		 RETURNING id, payload, created_at, updated_at`,
		orgID, entityID, encoded, userID,
	).Scan(&row.ID, &rawJSON, &row.CreatedAt, &row.UpdatedAt)
	if err != nil {
		return Row{}, err
	}
	if err := json.Unmarshal(rawJSON, &row.Payload); err != nil {
		return Row{}, err
	}
	return row, nil
}

// Patch aplica una edición parcial: valida solo las claves enviadas, las mezcla
// sobre el payload actual y guarda el resultado. La fila se bloquea para evitar
// perder actualizaciones concurrentes del mismo registro.
func Patch(ctx context.Context, tx pgx.Tx, orgID, entityID, rowID uuid.UUID, entity catalog.Entity, patch map[string]any) (Row, error) {
	if err := ValidatePayload(patch, entity.Fields, true); err != nil {
		return Row{}, err
	}

	var (
		current map[string]any
		rawJSON []byte
		created time.Time
		updated time.Time
	)
	err := tx.QueryRow(ctx,
		`SELECT payload, created_at, updated_at FROM core.record_entry
		 WHERE id = $1 AND org_id = $2 AND entity_id = $3 FOR UPDATE`,
		rowID, orgID, entityID,
	).Scan(&rawJSON, &created, &updated)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Row{}, ErrNotFound
		}
		return Row{}, err
	}
	if err := json.Unmarshal(rawJSON, &current); err != nil {
		return Row{}, err
	}
	if current == nil {
		current = map[string]any{}
	}
	for key, value := range patch {
		current[key] = value
	}
	if err := ValidatePayload(current, entity.Fields, false); err != nil {
		return Row{}, err
	}

	merged, err := json.Marshal(current)
	if err != nil {
		return Row{}, err
	}
	var returned []byte
	err = tx.QueryRow(ctx,
		`UPDATE core.record_entry SET payload = $1 WHERE id = $2 AND org_id = $3 AND entity_id = $4
		 RETURNING payload, created_at, updated_at`,
		merged, rowID, orgID, entityID,
	).Scan(&returned, &created, &updated)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Row{}, ErrNotFound
		}
		return Row{}, err
	}
	row := Row{ID: rowID, CreatedAt: created, UpdatedAt: updated}
	if err := json.Unmarshal(returned, &row.Payload); err != nil {
		return Row{}, err
	}
	return row, nil
}

// ValidatePayload comprueba claves, tipos y requisitos declarados en el catálogo.
// En modo parcial (PATCH) no exige los campos marcados como obligatorios.
func ValidatePayload(payload map[string]any, fields []catalog.Field, partial bool) error {
	if payload == nil {
		payload = map[string]any{}
	}
	if len(payload) > 128 {
		return fmt.Errorf("%w: demasiados campos en el payload", ErrValidation)
	}
	byKey := make(map[string]catalog.Field, len(fields))
	for _, field := range fields {
		byKey[field.Key] = field
	}

	for key, value := range payload {
		field, ok := byKey[key]
		if !ok {
			return fmt.Errorf("%w: campo desconocido %q", ErrValidation, key)
		}
		if err := validateValue(field, value); err != nil {
			return err
		}
	}

	if !partial {
		for _, field := range fields {
			if !field.ConfigValue().Required {
				continue
			}
			value, present := payload[field.Key]
			if !present || value == nil || value == "" {
				return fmt.Errorf("%w: el campo %q es obligatorio", ErrValidation, field.Key)
			}
		}
	}
	return nil
}

func validateValue(field catalog.Field, value any) error {
	if value == nil {
		// Un campo opcional puede limpiarse enviando null. Si es obligatorio, la
		// comprobación de requisitos de ValidatePayload lo rechaza.
		return nil
	}
	switch field.DataType {
	case query.TypeText:
		text, ok := value.(string)
		if !ok {
			return typeError(field, "texto")
		}
		if utf8.RuneCountInString(text) > 5000 {
			return fmt.Errorf("%w: el campo %q supera 5000 caracteres", ErrValidation, field.Key)
		}
	case query.TypeRelation:
		text, ok := value.(string)
		if !ok || text == "" {
			return typeError(field, "identificador de relación")
		}
		if utf8.RuneCountInString(text) > 200 {
			return fmt.Errorf("%w: el campo %q es demasiado largo", ErrValidation, field.Key)
		}
	case query.TypeEnum:
		text, ok := value.(string)
		if !ok {
			return typeError(field, "valor de enumeración")
		}
		options := field.ConfigValue().Options
		if len(options) > 0 {
			found := false
			for _, option := range options {
				if option == text {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("%w: el campo %q no contiene una opción permitida", ErrValidation, field.Key)
			}
		}
	case query.TypeNumber:
		number, err := toFloat(value)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
			return typeError(field, "número")
		}
	case query.TypeBoolean:
		if _, ok := value.(bool); !ok {
			return typeError(field, "booleano")
		}
	case query.TypeDate:
		text, ok := value.(string)
		if !ok {
			return typeError(field, "fecha ISO (YYYY-MM-DD)")
		}
		if _, err := time.Parse("2006-01-02", text); err != nil {
			if _, err := time.Parse(time.RFC3339, text); err != nil {
				return fmt.Errorf("%w: el campo %q debe ser una fecha ISO o RFC 3339", ErrValidation, field.Key)
			}
		}
	default:
		return fmt.Errorf("%w: tipo de campo no soportado para %q", ErrValidation, field.Key)
	}
	return nil
}

func typeError(field catalog.Field, expected string) error {
	return fmt.Errorf("%w: el campo %q debe ser %s", ErrValidation, field.Key, expected)
}

func toFloat(value any) (float64, error) {
	switch typed := value.(type) {
	case json.Number:
		return typed.Float64()
	case float64:
		return typed, nil
	case float32:
		return float64(typed), nil
	case int:
		return float64(typed), nil
	case int64:
		return float64(typed), nil
	case string:
		return strconv.ParseFloat(strings.TrimSpace(typed), 64)
	default:
		return 0, fmt.Errorf("no es numérico")
	}
}
