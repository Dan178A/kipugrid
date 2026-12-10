package query

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func testFields() FieldTypes {
	return FieldTypes{
		"nombre":   TypeText,
		"edad":     TypeNumber,
		"ingreso":  TypeDate,
		"activo":   TypeBoolean,
		"estado":   TypeEnum,
		"contacto": TypeText,
	}
}

func TestParseLimit(t *testing.T) {
	tests := []struct {
		raw     string
		want    int
		wantErr bool
	}{
		{"", DefaultLimit, false},
		{"10", 10, false},
		{"200", 200, false},
		{"0", 0, true},
		{"-5", 0, true},
		{"201", 0, true},
		{"abc", 0, true},
		{"1.5", 0, true},
	}
	for _, test := range tests {
		got, err := ParseLimit(test.raw)
		if test.wantErr {
			if err == nil {
				t.Fatalf("ParseLimit(%q) esperaba error", test.raw)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseLimit(%q) error inesperado: %v", test.raw, err)
		}
		if got != test.want {
			t.Fatalf("ParseLimit(%q) = %d, se esperaba %d", test.raw, got, test.want)
		}
	}
}

func TestParseSortValido(t *testing.T) {
	sorts, err := ParseSort("nombre,-edad:desc,ingreso:asc", testFields())
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(sorts) != 3 {
		t.Fatalf("se esperaban 3 criterios, llegaron %d", len(sorts))
	}
	if sorts[0].Key != "nombre" || sorts[0].Desc {
		t.Fatalf("primer criterio inesperado: %+v", sorts[0])
	}
	if sorts[1].Key != "edad" || !sorts[1].Desc {
		t.Fatalf("segundo criterio inesperado: %+v", sorts[1])
	}
	if sorts[2].Key != "ingreso" || sorts[2].Desc {
		t.Fatalf("tercer criterio inesperado: %+v", sorts[2])
	}
}

func TestParseSortRechazaInyeccion(t *testing.T) {
	attempts := []string{
		"nombre; DROP TABLE core.record_entry",
		"nombre' OR 1=1 --",
		"payload->>'nombre'",
		"(select 1)",
		"desconocido",
		"nombre:random",
		"id;--",
	}
	for _, attempt := range attempts {
		if _, err := ParseSort(attempt, testFields()); err == nil {
			t.Fatalf("ParseSort(%q) debía rechazarse", attempt)
		}
	}
}

func TestParseFilterValido(t *testing.T) {
	filters, err := ParseFilter("estado:eq:alta,edad:gt:18,activo:eq:true,ingreso:lt:2026-12-31,contacto:contains:ana", testFields())
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(filters) != 5 {
		t.Fatalf("se esperaban 5 filtros, llegaron %d", len(filters))
	}
	if filters[1].Values[0] != "18" {
		t.Fatalf("valor numérico inesperado: %q", filters[1].Values[0])
	}
}

func TestParseFilterIn(t *testing.T) {
	filters, err := ParseFilter("estado:in:baja|media|alta", testFields())
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(filters[0].Values) != 3 {
		t.Fatalf("se esperaban 3 valores, llegaron %d", len(filters[0].Values))
	}
}

func TestParseFilterRechazos(t *testing.T) {
	attempts := []string{
		"desconocido:eq:x",
		"nombre:regex:.*",
		"nombre:gt:x",                           // gt no aplica a texto
		"edad:contains:1",                       // contains no aplica a número
		"edad:eq:no-numero",                     // valor inválido
		"activo:eq:quizas",                      // booleano inválido
		"ingreso:eq:2026-13-01",                 // fecha inválida
		"nombre",                                // formato incompleto
		"nombre:eq",                             // formato incompleto
		"nombre' OR 1=1:eq:x",                   // clave con inyección
		"nombre:eq:x,",                          // filtro vacío
		"nombre:in:",                            // lista vacía de un elemento vacío
		"nombre:eq:" + strings.Repeat("a", 501), // demasiado largo
		"nombre:eq:a\x00b",                      // byte nulo
	}
	for _, attempt := range attempts {
		if _, err := ParseFilter(attempt, testFields()); err == nil {
			t.Fatalf("ParseFilter(%q) debía rechazarse", attempt)
		}
	}
}

func TestCompileParametrizaValores(t *testing.T) {
	orgID := uuid.New()
	entityID := uuid.New()
	injection := "x' OR 1=1 --"
	compiled, err := Compile(orgID, entityID, testFields(), Query{
		Limit:  25,
		Filter: []Filter{{Key: "nombre", Op: "eq", Values: []string{injection}}},
	})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if strings.Contains(compiled.SQL, injection) {
		t.Fatalf("el valor del cliente quedó interpolado en el SQL: %s", compiled.SQL)
	}
	if strings.Contains(strings.ToUpper(compiled.SQL), "OR 1=1") {
		t.Fatalf("el SQL contiene una inyección: %s", compiled.SQL)
	}
	found := false
	for _, arg := range compiled.Args {
		if text, ok := arg.(string); ok && text == injection {
			found = true
		}
	}
	if !found {
		t.Fatalf("el valor no viajó como parámetro: %#v", compiled.Args)
	}
}

func TestCompileNumericoUsaConversionSegura(t *testing.T) {
	compiled, err := Compile(uuid.New(), uuid.New(), testFields(), Query{
		Filter: []Filter{{Key: "edad", Op: "gt", Values: []string{"18"}}},
	})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if !strings.Contains(compiled.SQL, "core.safe_num(payload->>'edad')") {
		t.Fatalf("falta la conversión segura para número: %s", compiled.SQL)
	}
}

func TestCompileContainsEscapaComodines(t *testing.T) {
	compiled, err := Compile(uuid.New(), uuid.New(), testFields(), Query{
		Filter: []Filter{{Key: "nombre", Op: "contains", Values: []string{"100%_real"}}},
	})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	found := false
	for _, arg := range compiled.Args {
		if text, ok := arg.(string); ok && text == `%100\%\_real%` {
			found = true
		}
	}
	if !found {
		t.Fatalf("el patrón LIKE no se escapó: %#v", compiled.Args)
	}
	if !strings.Contains(compiled.SQL, `ESCAPE '\'`) {
		t.Fatalf("falta la cláusula ESCAPE: %s", compiled.SQL)
	}
}

func TestCompileRechazaCursorDesalineado(t *testing.T) {
	cursor := &Cursor{Values: []*string{stringPtr("x")}, ID: uuid.NewString()}
	if _, err := Compile(uuid.New(), uuid.New(), testFields(), Query{
		Sort:   []Sort{{Key: "nombre"}, {Key: "edad"}},
		Cursor: cursor,
	}); err == nil {
		t.Fatal("se esperaba error por cursor con menos valores que el ordenamiento")
	}
}

func TestCursorRoundTrip(t *testing.T) {
	values := []*string{stringPtr("2026-01-01T00:00:00.000001Z"), stringPtr("Lucía")}
	id := uuid.New()
	encoded := EncodeCursor(values, id)
	cursor, err := ParseCursor(encoded)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if cursor.ID != id.String() {
		t.Fatalf("id inesperado: %s", cursor.ID)
	}
	if len(cursor.Values) != 2 || *cursor.Values[0] != *values[0] || *cursor.Values[1] != *values[1] {
		t.Fatalf("valores inesperados: %#v", cursor.Values)
	}
}

func TestCursorConNull(t *testing.T) {
	encoded := EncodeCursor([]*string{nil, stringPtr("texto")}, uuid.New())
	cursor, err := ParseCursor(encoded)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if cursor.Values[0] != nil || cursor.Values[1] == nil {
		t.Fatalf("no se preservó el NULL del cursor: %#v", cursor.Values)
	}
}

func TestParseCursorMalformado(t *testing.T) {
	attempts := []string{
		"no-es-base64!!",
		"eyJ2IjpbXSwiaWQiOiJuby11dWlkIn0",    // JSON con uuid inválido
		"eyJ2IjpbXSwiaWQiOiIiwiZXh0cmEiOjF9", // campo desconocido
	}
	for _, attempt := range attempts {
		if _, err := ParseCursor(attempt); err == nil {
			t.Fatalf("ParseCursor(%q) debía rechazarse", attempt)
		}
	}
}

func TestCompileOrdenaConDesempate(t *testing.T) {
	compiled, err := Compile(uuid.New(), uuid.New(), testFields(), Query{
		Sort: []Sort{{Key: "nombre", Desc: false}},
	})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(compiled.Sort) != 2 || compiled.Sort[1].Key != "id" || compiled.Sort[1].Desc {
		t.Fatalf("el desempate por id no se añadió correctamente: %+v", compiled.Sort)
	}
	if !strings.Contains(compiled.SQL, "ORDER BY") || !strings.Contains(compiled.SQL, "NULLS LAST") {
		t.Fatalf("ordenamiento inesperado: %s", compiled.SQL)
	}
}

func TestCompileRechazaLimiteYEntidadesInvalidas(t *testing.T) {
	if _, err := Compile(uuid.New(), uuid.New(), testFields(), Query{Limit: MaxLimit + 1}); err == nil {
		t.Fatal("se esperaba error por límite excesivo")
	}
	if _, err := Compile(uuid.Nil, uuid.New(), testFields(), Query{}); err == nil {
		t.Fatal("se esperaba error por organización vacía")
	}
}

func stringPtr(value string) *string { return &value }
