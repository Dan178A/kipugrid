// Package query compila filtros, ordenamientos y cursores de paginación keyset
// contra una lista blanca de columnas del catálogo. Nunca se interpola texto del
// cliente en el SQL: los identificadores se validan y los valores viajan como
// parámetros de pgx.
package query

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	// DefaultLimit se usa cuando el cliente no envía limit.
	DefaultLimit = 50
	// MaxLimit es el techo duro de filas por página.
	MaxLimit = 200
	// MaxFilters evita consultas desmesuradas.
	MaxFilters = 12
	// MaxSorts limita el ordenamiento compuesto.
	MaxSorts = 4
)

// Tipos lógicos admitidos por el catálogo.
const (
	TypeText      = "text"
	TypeNumber    = "number"
	TypeDate      = "date"
	TypeBoolean   = "boolean"
	TypeEnum      = "enum"
	TypeRelation  = "relation"
	TypeTimestamp = "timestamp"
	TypeUUID      = "uuid"
)

var (
	// ErrInvalidQuery agrupa los rechazos de entradas malformadas.
	ErrInvalidQuery = errors.New("consulta inválida")

	keyPattern  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// FieldTypes mapea la clave de un campo a su data_type del catálogo.
type FieldTypes map[string]string

// Sort representa una columna de ordenamiento.
type Sort struct {
	Key  string
	Desc bool
}

// Filter representa un predicado tipado.
type Filter struct {
	Key    string
	Op     string
	Values []string
}

// Cursor contiene los valores de la última fila y su id, ambos serializados como
// texto para desacoplar el cursor del driver. Un nil representa NULL.
type Cursor struct {
	Values []*string
	ID     string
}

// Query es la consulta ya validada que llega al compilador.
type Query struct {
	Limit  int
	Sort   []Sort
	Filter []Filter
	Cursor *Cursor
}

// Compiled es el resultado: SQL con placeholders y argumentos en orden.
type Compiled struct {
	SQL  string
	Args []any
	Sort []Sort // orden final, incluyendo el desempate por id
}

// ParseLimit valida el parámetro limit (default 50, máximo 200).
func ParseLimit(raw string) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return DefaultLimit, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%w: limit debe ser un entero positivo", ErrInvalidQuery)
	}
	if value > MaxLimit {
		return 0, fmt.Errorf("%w: limit no puede superar %d", ErrInvalidQuery, MaxLimit)
	}
	return value, nil
}

// ParseSort interpreta `sort=campo,-otro` (el prefijo - indica descendente).
// También acepta `campo:desc|campo:asc` para clientes más explícitos.
func ParseSort(raw string, fields FieldTypes) ([]Sort, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []Sort{{Key: "created_at", Desc: true}}, nil
	}

	parts := strings.Split(raw, ",")
	if len(parts) > MaxSorts {
		return nil, fmt.Errorf("%w: demasiados criterios de ordenamiento", ErrInvalidQuery)
	}

	sorts := make([]Sort, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("%w: criterio de ordenamiento vacío", ErrInvalidQuery)
		}
		desc := false
		if strings.HasPrefix(part, "-") {
			desc = true
			part = strings.TrimPrefix(part, "-")
		} else if strings.HasPrefix(part, "+") {
			part = strings.TrimPrefix(part, "+")
		}
		if key, direction, ok := strings.Cut(part, ":"); ok {
			part = key
			switch strings.ToLower(direction) {
			case "asc":
				desc = false
			case "desc":
				desc = true
			default:
				return nil, fmt.Errorf("%w: dirección de ordenamiento desconocida", ErrInvalidQuery)
			}
		}
		if part == "" {
			return nil, fmt.Errorf("%w: criterio de ordenamiento vacío", ErrInvalidQuery)
		}
		if _, err := keyType(part, fields); err != nil {
			return nil, err
		}
		if seen[part] {
			continue
		}
		seen[part] = true
		sorts = append(sorts, Sort{Key: part, Desc: desc})
	}
	return sorts, nil
}

// ParseCursor decodifica el cursor opaco base64url. El contenido se valida de
// nuevo al compilar la consulta, contra los tipos de las columnas ordenadas.
func ParseCursor(raw string) (*Cursor, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 2048 {
		return nil, fmt.Errorf("%w: cursor demasiado largo", ErrInvalidQuery)
	}
	raw = strings.TrimRight(raw, "=")

	payload, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		// Tolerar cursores que llegaron con padding o como query escape.
		if unescaped, unescapeErr := url.QueryUnescape(raw); unescapeErr == nil {
			payload, err = base64.RawURLEncoding.DecodeString(unescaped)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: cursor malformado", ErrInvalidQuery)
		}
	}

	var decoded struct {
		Values []*string `json:"v"`
		ID     string    `json:"id"`
	}
	decoder := json.NewDecoder(strings.NewReader(string(payload)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return nil, fmt.Errorf("%w: cursor malformado", ErrInvalidQuery)
	}
	if decoded.ID == "" {
		return nil, fmt.Errorf("%w: cursor sin identificador", ErrInvalidQuery)
	}
	if _, err := uuid.Parse(decoded.ID); err != nil {
		return nil, fmt.Errorf("%w: cursor con identificador inválido", ErrInvalidQuery)
	}

	cursor := &Cursor{ID: decoded.ID, Values: decoded.Values}
	return cursor, nil
}

// EncodeCursor serializa los valores ya textualizados de la última fila.
func EncodeCursor(values []*string, id uuid.UUID) string {
	encoded := struct {
		Values []*string `json:"v"`
		ID     string    `json:"id"`
	}{Values: values, ID: id.String()}
	payload, _ := json.Marshal(encoded)
	return base64.RawURLEncoding.EncodeToString(payload)
}

// ParseFilter interpreta `clave:operador:valor` separados por comas. Los valores de
// `in` se separan con `|`. Cada clave debe existir en el catálogo y cada operador
// debe ser compatible con el tipo del campo.
func ParseFilter(raw string, fields FieldTypes) ([]Filter, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	if len(parts) > MaxFilters {
		return nil, fmt.Errorf("%w: demasiados filtros", ErrInvalidQuery)
	}

	filters := make([]Filter, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("%w: filtro vacío", ErrInvalidQuery)
		}
		pieces := strings.SplitN(part, ":", 3)
		if len(pieces) != 3 {
			return nil, fmt.Errorf("%w: el filtro debe tener el formato clave:operador:valor", ErrInvalidQuery)
		}
		key := strings.TrimSpace(pieces[0])
		op := strings.ToLower(strings.TrimSpace(pieces[1]))
		value := pieces[2]
		if !keyPattern.MatchString(key) {
			return nil, fmt.Errorf("%w: campo de filtro desconocido", ErrInvalidQuery)
		}

		dataType, err := keyType(key, fields)
		if err != nil {
			return nil, err
		}
		if !operatorAllowed(op, dataType) {
			return nil, fmt.Errorf("%w: operador %q no permitido para el campo %q", ErrInvalidQuery, op, key)
		}

		values := []string{value}
		if op == "in" {
			values = strings.Split(value, "|")
			if len(values) == 0 || len(values) > 50 {
				return nil, fmt.Errorf("%w: lista de valores inválida", ErrInvalidQuery)
			}
			for _, item := range values {
				if strings.TrimSpace(item) == "" {
					return nil, fmt.Errorf("%w: la lista de valores contiene un elemento vacío", ErrInvalidQuery)
				}
			}
		}
		for i, item := range values {
			normalized, err := validateValue(dataType, item)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidQuery, err)
			}
			values[i] = normalized
		}
		filters = append(filters, Filter{Key: key, Op: op, Values: values})
	}
	return filters, nil
}

func operatorAllowed(op, dataType string) bool {
	switch op {
	case "eq", "in":
		return true
	case "contains":
		return dataType == TypeText || dataType == TypeEnum || dataType == TypeRelation
	case "gt", "lt":
		return dataType == TypeNumber || dataType == TypeDate || dataType == TypeTimestamp
	default:
		return false
	}
}

func validateValue(dataType, value string) (string, error) {
	if strings.ContainsRune(value, '\x00') {
		return "", errors.New("el valor contiene un byte nulo")
	}
	if len(value) > 500 {
		return "", errors.New("el valor es demasiado largo")
	}
	switch dataType {
	case TypeText, TypeEnum, TypeRelation:
		if value == "" && dataType != TypeText {
			return "", errors.New("el valor no puede estar vacío")
		}
		return value, nil
	case TypeNumber:
		trimmed := strings.TrimSpace(value)
		parsed, err := strconv.ParseFloat(trimmed, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return "", fmt.Errorf("el valor %q no es numérico", value)
		}
		return strconv.FormatFloat(parsed, 'f', -1, 64), nil
	case TypeDate:
		trimmed := strings.TrimSpace(value)
		if datePattern.MatchString(trimmed) {
			if _, err := time.Parse("2006-01-02", trimmed); err != nil {
				return "", fmt.Errorf("la fecha %q no es válida", value)
			}
			return trimmed, nil
		}
		parsed, err := time.Parse(time.RFC3339, trimmed)
		if err != nil {
			return "", fmt.Errorf("la fecha %q no es válida", value)
		}
		return parsed.Format("2006-01-02"), nil
	case TypeBoolean:
		parsed, err := strconv.ParseBool(strings.TrimSpace(value))
		if err != nil {
			return "", fmt.Errorf("el valor %q no es booleano", value)
		}
		return strconv.FormatBool(parsed), nil
	case TypeTimestamp:
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(value))
		if err != nil {
			return "", fmt.Errorf("la marca de tiempo %q no es válida", value)
		}
		return parsed.UTC().Format(time.RFC3339Nano), nil
	default:
		return "", errors.New("tipo de campo desconocido")
	}
}

func keyType(key string, fields FieldTypes) (string, error) {
	switch key {
	case "id":
		return TypeUUID, nil
	case "created_at", "updated_at":
		return TypeTimestamp, nil
	}
	if !keyPattern.MatchString(key) {
		return "", fmt.Errorf("%w: campo desconocido", ErrInvalidQuery)
	}
	dataType, ok := fields[key]
	if !ok {
		return "", fmt.Errorf("%w: campo desconocido", ErrInvalidQuery)
	}
	switch dataType {
	case TypeText, TypeNumber, TypeDate, TypeBoolean, TypeEnum, TypeRelation:
		return dataType, nil
	default:
		return "", fmt.Errorf("%w: tipo de campo no soportado", ErrInvalidQuery)
	}
}

// Compile construye la consulta de lectura. El SELECT devuelve id, payload,
// created_at, updated_at y una columna textual sort_i por cada criterio de orden,
// necesaria para emitir el próximo cursor.
func Compile(orgID, entityID uuid.UUID, fields FieldTypes, q Query) (Compiled, error) {
	if orgID == uuid.Nil || entityID == uuid.Nil {
		return Compiled{}, fmt.Errorf("%w: organización o entidad inválida", ErrInvalidQuery)
	}
	limit := q.Limit
	if limit == 0 {
		limit = DefaultLimit
	}
	if limit < 0 || limit > MaxLimit {
		return Compiled{}, fmt.Errorf("%w: límite fuera de rango", ErrInvalidQuery)
	}

	sorts, err := normalizeSorts(q.Sort, fields)
	if err != nil {
		return Compiled{}, err
	}

	b := &builder{args: []any{orgID, entityID}}
	where := []string{"org_id = $1", "entity_id = $2"}

	filters, err := normalizeFilters(q.Filter, fields)
	if err != nil {
		return Compiled{}, err
	}
	for _, filter := range filters {
		condition, err := b.filterCondition(filter, fields)
		if err != nil {
			return Compiled{}, err
		}
		where = append(where, condition)
	}

	if q.Cursor != nil {
		if len(q.Cursor.Values) != len(sorts) {
			return Compiled{}, fmt.Errorf("%w: el cursor no corresponde al ordenamiento actual", ErrInvalidQuery)
		}
		condition, err := b.cursorCondition(sorts, q.Cursor, fields)
		if err != nil {
			return Compiled{}, err
		}
		where = append(where, condition)
	}

	selectColumns := []string{"id", "payload", "created_at", "updated_at"}
	orderBy := make([]string, 0, len(sorts))
	for i, sort := range sorts {
		expr, err := sortExpr(sort.Key, fields)
		if err != nil {
			return Compiled{}, err
		}
		selectColumns = append(selectColumns, fmt.Sprintf("%s AS sort_%d", textExpr(sort.Key, fields), i))
		direction := "ASC"
		if sort.Desc {
			direction = "DESC"
		}
		orderBy = append(orderBy, fmt.Sprintf("%s %s NULLS LAST", expr, direction))
	}

	b.args = append(b.args, limit+1)
	sql := fmt.Sprintf(
		"SELECT %s FROM core.record_entry WHERE %s ORDER BY %s LIMIT $%d",
		strings.Join(selectColumns, ", "),
		strings.Join(where, " AND "),
		strings.Join(orderBy, ", "),
		len(b.args),
	)
	return Compiled{SQL: sql, Args: b.args, Sort: sorts}, nil
}

// normalizeSorts valida de nuevo las claves y fuerza el desempate final por id.
func normalizeSorts(sorts []Sort, fields FieldTypes) ([]Sort, error) {
	if len(sorts) == 0 {
		sorts = []Sort{{Key: "created_at", Desc: true}}
	}
	cleaned := make([]Sort, 0, len(sorts)+1)
	seen := map[string]bool{}
	idDesc := true
	for _, sort := range sorts {
		if sort.Key == "id" {
			idDesc = sort.Desc
			continue
		}
		if _, err := keyType(sort.Key, fields); err != nil {
			return nil, err
		}
		if seen[sort.Key] {
			continue
		}
		seen[sort.Key] = true
		cleaned = append(cleaned, sort)
		idDesc = sort.Desc
	}
	if len(cleaned) == 0 && len(sorts) == 1 && sorts[0].Key == "id" {
		idDesc = sorts[0].Desc
	}
	cleaned = append(cleaned, Sort{Key: "id", Desc: idDesc})
	return cleaned, nil
}

func normalizeFilters(filters []Filter, fields FieldTypes) ([]Filter, error) {
	if len(filters) > MaxFilters {
		return nil, fmt.Errorf("%w: demasiados filtros", ErrInvalidQuery)
	}
	cleaned := make([]Filter, 0, len(filters))
	for _, filter := range filters {
		if !keyPattern.MatchString(filter.Key) {
			return nil, fmt.Errorf("%w: campo de filtro desconocido", ErrInvalidQuery)
		}
		dataType, err := keyType(filter.Key, fields)
		if err != nil {
			return nil, err
		}
		if dataType == TypeUUID || dataType == TypeTimestamp {
			return nil, fmt.Errorf("%w: campo no filtrable", ErrInvalidQuery)
		}
		if !operatorAllowed(filter.Op, dataType) {
			return nil, fmt.Errorf("%w: operador no permitido", ErrInvalidQuery)
		}
		values := filter.Values
		if filter.Op != "in" && len(values) != 1 {
			return nil, fmt.Errorf("%w: filtro malformado", ErrInvalidQuery)
		}
		normalized := make([]string, len(values))
		for i, value := range values {
			v, err := validateValue(dataType, value)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidQuery, err)
			}
			normalized[i] = v
		}
		cleaned = append(cleaned, Filter{Key: filter.Key, Op: filter.Op, Values: normalized})
	}
	return cleaned, nil
}

type builder struct {
	args []any
}

func (b *builder) add(value any) string {
	b.args = append(b.args, value)
	return fmt.Sprintf("$%d", len(b.args))
}

func (b *builder) filterCondition(filter Filter, fields FieldTypes) (string, error) {
	dataType, err := keyType(filter.Key, fields)
	if err != nil {
		return "", err
	}
	expr, err := sortExpr(filter.Key, fields)
	if err != nil {
		return "", err
	}

	switch filter.Op {
	case "eq":
		placeholder := b.filterPlaceholder(dataType, filter.Values[0])
		return fmt.Sprintf("%s = %s", expr, placeholder), nil
	case "contains":
		pattern := "%" + escapeLike(filter.Values[0]) + "%"
		return fmt.Sprintf("%s ILIKE %s ESCAPE '\\'", expr, b.add(pattern)), nil
	case "gt", "lt":
		operator := ">"
		if filter.Op == "lt" {
			operator = "<"
		}
		placeholder := b.filterPlaceholder(dataType, filter.Values[0])
		return fmt.Sprintf("%s %s %s", expr, operator, placeholder), nil
	case "in":
		if len(filter.Values) == 0 {
			return "", fmt.Errorf("%w: lista vacía", ErrInvalidQuery)
		}
		switch dataType {
		case TypeNumber:
			values := make([]float64, len(filter.Values))
			for i, raw := range filter.Values {
				parsed, err := strconv.ParseFloat(raw, 64)
				if err != nil {
					return "", fmt.Errorf("%w: valor numérico inválido", ErrInvalidQuery)
				}
				values[i] = parsed
			}
			return fmt.Sprintf("%s = ANY(%s::float8[])", expr, b.add(values)), nil
		case TypeBoolean:
			values := make([]bool, len(filter.Values))
			for i, raw := range filter.Values {
				parsed, err := strconv.ParseBool(raw)
				if err != nil {
					return "", fmt.Errorf("%w: valor booleano inválido", ErrInvalidQuery)
				}
				values[i] = parsed
			}
			return fmt.Sprintf("%s = ANY(%s::boolean[])", expr, b.add(values)), nil
		case TypeDate:
			placeholders := make([]string, len(filter.Values))
			for i, raw := range filter.Values {
				placeholders[i] = b.add(raw) + "::date"
			}
			return fmt.Sprintf("%s = ANY(ARRAY[%s])", expr, strings.Join(placeholders, ", ")), nil
		default:
			return fmt.Sprintf("%s = ANY(%s::text[])", expr, b.add(filter.Values)), nil
		}
	default:
		return "", fmt.Errorf("%w: operador no permitido", ErrInvalidQuery)
	}
}

func (b *builder) filterPlaceholder(dataType, value string) string {
	switch dataType {
	case TypeNumber:
		parsed, _ := strconv.ParseFloat(value, 64)
		return b.add(parsed)
	case TypeDate:
		return b.add(value) + "::date"
	case TypeBoolean:
		parsed, _ := strconv.ParseBool(value)
		return b.add(parsed)
	case TypeTimestamp:
		parsed, _ := time.Parse(time.RFC3339Nano, value)
		return b.add(parsed)
	case TypeUUID:
		return b.add(value) + "::uuid"
	default:
		return b.add(value)
	}
}

// cursorCondition implementa la comparación lexicográfica con NULLS LAST:
// ((c0 > v0) OR (c0 = v0 AND c1 > v1) OR ...).
func (b *builder) cursorCondition(sorts []Sort, cursor *Cursor, fields FieldTypes) (string, error) {
	equals := make([]string, 0, len(sorts))
	alternatives := make([]string, 0, len(sorts))

	for i, sort := range sorts {
		dataType, err := keyType(sort.Key, fields)
		if err != nil {
			return "", err
		}
		expr, err := sortExpr(sort.Key, fields)
		if err != nil {
			return "", err
		}
		raw := cursor.Values[i]
		isNull := raw == nil

		parts := make([]string, 0, len(equals)+1)
		if len(equals) > 0 {
			parts = append(parts, "("+strings.Join(equals, " AND ")+")")
		}

		if isNull {
			// En un orden NULLS LAST no hay filas después de un valor nulo.
			parts = append(parts, "FALSE")
		} else {
			placeholder, err := b.cursorPlaceholder(dataType, *raw)
			if err != nil {
				return "", err
			}
			operator := ">"
			if sort.Desc {
				operator = "<"
			}
			parts = append(parts, fmt.Sprintf("(%s %s %s OR %s IS NULL)", expr, operator, placeholder, expr))
		}
		alternatives = append(alternatives, "("+strings.Join(parts, " AND ")+")")

		if isNull {
			equals = append(equals, fmt.Sprintf("%s IS NULL", expr))
		} else {
			placeholder, err := b.cursorPlaceholder(dataType, *raw)
			if err != nil {
				return "", err
			}
			equals = append(equals, fmt.Sprintf("%s = %s", expr, placeholder))
		}
	}
	return "(" + strings.Join(alternatives, " OR ") + ")", nil
}

func (b *builder) cursorPlaceholder(dataType, raw string) (string, error) {
	switch dataType {
	case TypeNumber:
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return "", fmt.Errorf("%w: cursor con valor numérico inválido", ErrInvalidQuery)
		}
		return b.add(parsed), nil
	case TypeDate:
		if !datePattern.MatchString(raw) {
			return "", fmt.Errorf("%w: cursor con fecha inválida", ErrInvalidQuery)
		}
		return b.add(raw) + "::date", nil
	case TypeBoolean:
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return "", fmt.Errorf("%w: cursor con valor booleano inválido", ErrInvalidQuery)
		}
		return b.add(parsed), nil
	case TypeTimestamp:
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return "", fmt.Errorf("%w: cursor con marca de tiempo inválida", ErrInvalidQuery)
		}
		return b.add(parsed), nil
	case TypeUUID:
		if _, err := uuid.Parse(raw); err != nil {
			return "", fmt.Errorf("%w: cursor con identificador inválido", ErrInvalidQuery)
		}
		return b.add(raw) + "::uuid", nil
	default:
		return b.add(raw), nil
	}
}

func sortExpr(key string, fields FieldTypes) (string, error) {
	switch key {
	case "id":
		return "id", nil
	case "created_at":
		return "created_at", nil
	case "updated_at":
		return "updated_at", nil
	}
	dataType, err := keyType(key, fields)
	if err != nil {
		return "", err
	}
	payload := "payload->>'" + key + "'"
	switch dataType {
	case TypeNumber:
		return "core.safe_num(" + payload + ")", nil
	case TypeDate:
		return "core.safe_date(" + payload + ")", nil
	case TypeBoolean:
		return "core.safe_bool(" + payload + ")", nil
	default:
		return payload, nil
	}
}

func textExpr(key string, fields FieldTypes) string {
	switch key {
	case "id":
		return "id::text"
	case "created_at":
		return "to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS.US\"Z\"')"
	case "updated_at":
		return "to_char(updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS.US\"Z\"')"
	}
	dataType := fields[key]
	payload := "payload->>'" + key + "'"
	switch dataType {
	case TypeNumber:
		return "core.safe_num(" + payload + ")::text"
	case TypeDate:
		return "core.safe_date(" + payload + ")::text"
	case TypeBoolean:
		return "core.safe_bool(" + payload + ")::text"
	default:
		return payload
	}
}

func escapeLike(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(value)
}
