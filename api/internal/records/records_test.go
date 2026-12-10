package records

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/local/kipugrid-api/internal/catalog"
)

func fields() []catalog.Field {
	return []catalog.Field{
		{Key: "nombre", Label: "Nombre", DataType: "text", Config: json.RawMessage(`{"required":true}`)},
		{Key: "edad", Label: "Edad", DataType: "number"},
		{Key: "ingreso", Label: "Ingreso", DataType: "date"},
		{Key: "activo", Label: "Activo", DataType: "boolean"},
		{Key: "estado", Label: "Estado", DataType: "enum", Config: json.RawMessage(`{"options":["abierto","cerrado"]}`)},
		{Key: "contacto", Label: "Contacto", DataType: "relation"},
	}
}

func TestValidatePayloadValido(t *testing.T) {
	payload := map[string]any{
		"nombre":   "Ana",
		"edad":     json.Number("34.5"),
		"ingreso":  "2026-05-01",
		"activo":   true,
		"estado":   "abierto",
		"contacto": "uuid-relacion",
	}
	if err := ValidatePayload(payload, fields(), false); err != nil {
		t.Fatalf("payload válido rechazado: %v", err)
	}
}

func TestValidatePayloadRechazaDesconocido(t *testing.T) {
	err := ValidatePayload(map[string]any{"nombre": "Ana", "password": "x"}, fields(), false)
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("se esperaba ErrValidation, llegó %v", err)
	}
}

func TestValidatePayloadRequerido(t *testing.T) {
	if err := ValidatePayload(map[string]any{}, fields(), false); err == nil {
		t.Fatal("se esperaba error por campo obligatorio ausente")
	}
	if err := ValidatePayload(map[string]any{}, fields(), true); err != nil {
		t.Fatalf("el modo parcial no debe exigir campos obligatorios: %v", err)
	}
}

func TestValidatePayloadTipos(t *testing.T) {
	tests := []map[string]any{
		{"nombre": "Ana", "edad": "no-numero"},
		{"nombre": "Ana", "activo": "true"},
		{"nombre": "Ana", "ingreso": "2026-99-99"},
		{"nombre": "Ana", "estado": "inventado"},
		{"nombre": 5},
		{"nombre": nil},
		{"nombre": "Ana", "contacto": ""},
	}
	for _, payload := range tests {
		if err := ValidatePayload(payload, fields(), false); err == nil {
			t.Fatalf("payload inválido aceptado: %#v", payload)
		}
	}
}

func TestValidatePayloadNumeroInfinito(t *testing.T) {
	if err := ValidatePayload(map[string]any{"nombre": "Ana", "edad": json.Number("NaN")}, fields(), false); err == nil {
		t.Fatal("NaN debe rechazarse")
	}
}

func TestValidatePayloadNullEnCampoOpcional(t *testing.T) {
	if err := ValidatePayload(map[string]any{"nombre": "Ana", "edad": nil}, fields(), false); err != nil {
		t.Fatalf("null en un campo opcional debe permitirse para poder limpiarlo: %v", err)
	}
}
