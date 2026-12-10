package auth

import (
	"strings"
	"testing"
)

func TestHashPasswordYVerify(t *testing.T) {
	hash, err := HashPassword("clave-segura-123")
	if err != nil {
		t.Fatalf("error al hashear: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("formato de hash inesperado: %s", hash)
	}
	ok, err := VerifyPassword(hash, "clave-segura-123")
	if err != nil {
		t.Fatalf("error al verificar: %v", err)
	}
	if !ok {
		t.Fatal("la contraseña correcta no fue aceptada")
	}
	wrong, err := VerifyPassword(hash, "otra-clave")
	if err != nil {
		t.Fatalf("error al verificar contraseña incorrecta: %v", err)
	}
	if wrong {
		t.Fatal("una contraseña incorrecta fue aceptada")
	}
}

func TestHashPasswordSalDistinta(t *testing.T) {
	first, err := HashPassword("misma-clave")
	if err != nil {
		t.Fatal(err)
	}
	second, err := HashPassword("misma-clave")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("dos hashes de la misma contraseña no deben coincidir (sal aleatoria)")
	}
}

func TestHashPasswordVacia(t *testing.T) {
	if _, err := HashPassword(""); err == nil {
		t.Fatal("se esperaba error con contraseña vacía")
	}
}

func TestVerifyPasswordHashInvalido(t *testing.T) {
	attempts := []string{
		"",
		"texto-plano",
		"$argon2id$v=19$m=65536,t=3,p=2$abc$def",
		"$argon2i$v=19$m=65536,t=3,p=2$YWJjZGVmZ2hpamtsbW5vcA$YWJjZGVmZ2hpamtsbW5vcA",
		"$argon2id$v=18$m=65536,t=3,p=2$YWJjZGVmZ2hpamtsbW5vcA$YWJjZGVmZ2hpamtsbW5vcA",
	}
	for _, attempt := range attempts {
		if _, err := VerifyPassword(attempt, "x"); err == nil {
			t.Fatalf("VerifyPassword(%q) debía rechazar el hash", attempt)
		}
	}
}

func TestSessionTokenYHash(t *testing.T) {
	token, hash, err := NewSessionToken()
	if err != nil {
		t.Fatalf("error al generar token: %v", err)
	}
	if len(token) < 40 {
		t.Fatalf("token demasiado corto: %q", token)
	}
	if len(hash) != 64 {
		t.Fatalf("hash SHA-256 con longitud inesperada: %d", len(hash))
	}
	if hash != HashToken(token) {
		t.Fatal("HashToken no es determinista")
	}
	if HashToken(token) == token {
		t.Fatal("el hash no debe ser igual al token")
	}
	other, _, err := NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	if other == token {
		t.Fatal("dos tokens deben ser distintos")
	}
}
