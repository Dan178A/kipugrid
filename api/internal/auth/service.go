package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/local/kipugrid-api/internal/db"
)

// Errores públicos del servicio de autenticación. Las capas HTTP los traducen a
// mensajes genéricos para no filtrar si un correo existe o no.
var (
	ErrInvalidCredentials = errors.New("credenciales inválidas")
	ErrInvalidSession     = errors.New("sesión inválida o expirada")
	ErrInactiveUser       = errors.New("la cuenta está desactivada")
)

// User es la identidad mínima que viaja en el contexto de una petición.
type User struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
}

// Session combina la identidad resuelta con el hash del token presentado.
type Session struct {
	User      User
	TokenHash string
	ExpiresAt time.Time
}

// Organization es una pertenencia visible para el usuario autenticado.
type Organization struct {
	Slug string
	Name string
	Role string
}

// Service expone las operaciones de autenticación y sesión sobre PostgreSQL.
type Service struct {
	Pool *pgxpool.Pool
	TTL  time.Duration
	Now  func() time.Time
}

// NewService construye el servicio con la vigencia de sesión indicada.
func NewService(pool *pgxpool.Pool, ttl time.Duration) *Service {
	return &Service{Pool: pool, TTL: ttl, Now: time.Now}
}

// Authenticate valida correo y contraseña. La búsqueda de credenciales se hace
// mediante core.login_lookup, una función SECURITY DEFINER mínima que solo devuelve
// el hash necesario; el resto de la cuenta se carga después bajo contexto de tenant.
func (s *Service) Authenticate(ctx context.Context, email, password string) (User, error) {
	if email == "" || password == "" {
		return User{}, ErrInvalidCredentials
	}

	var (
		userID       uuid.UUID
		passwordHash string
		active       bool
	)
	err := s.Pool.QueryRow(ctx,
		"SELECT user_id, password_hash, is_active FROM core.login_lookup($1)",
		email,
	).Scan(&userID, &passwordHash, &active)
	if err != nil {
		if db.IsNoRows(err) {
			return User{}, ErrInvalidCredentials
		}
		return User{}, fmt.Errorf("resolver credenciales: %w", err)
	}
	if !active {
		return User{}, ErrInactiveUser
	}

	match, err := VerifyPassword(passwordHash, password)
	if err != nil {
		return User{}, fmt.Errorf("verificar contraseña: %w", err)
	}
	if !match {
		return User{}, ErrInvalidCredentials
	}

	var user User
	user.ID = userID
	err = db.WithTenantTx(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			"SELECT email, display_name FROM core.user_account WHERE id = $1",
			userID,
		).Scan(&user.Email, &user.DisplayName)
	})
	if err != nil {
		return User{}, fmt.Errorf("cargar cuenta: %w", err)
	}
	return user, nil
}

// CreateSession emite un token opaco y persiste únicamente su hash. La inserción
// se hace bajo contexto de tenant porque la política RLS de auth_session exige que
// user_id coincida con app.current_user_id.
func (s *Service) CreateSession(ctx context.Context, userID uuid.UUID) (token string, expiresAt time.Time, err error) {
	token, tokenHash, err := NewSessionToken()
	if err != nil {
		return "", time.Time{}, err
	}
	expiresAt = s.Now().Add(s.TTL)
	err = db.WithTenantTx(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO core.auth_session (token_hash, user_id, expires_at)
			 VALUES ($1, $2, $3)`,
			tokenHash, userID, expiresAt,
		)
		return err
	})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("crear sesión: %w", err)
	}
	return token, expiresAt, nil
}

// ResolveSession valida un token y devuelve la identidad asociada. session_resolve
// es SECURITY DEFINER porque se ejecuta antes de conocer al usuario.
func (s *Service) ResolveSession(ctx context.Context, token string) (Session, error) {
	if token == "" {
		return Session{}, ErrInvalidSession
	}
	tokenHash := HashToken(token)

	var (
		userID    uuid.UUID
		expiresAt time.Time
	)
	err := s.Pool.QueryRow(ctx,
		"SELECT user_id, expires_at FROM core.session_resolve($1)",
		tokenHash,
	).Scan(&userID, &expiresAt)
	if err != nil {
		if db.IsNoRows(err) {
			return Session{}, ErrInvalidSession
		}
		return Session{}, fmt.Errorf("resolver sesión: %w", err)
	}

	session := Session{TokenHash: tokenHash, ExpiresAt: expiresAt}
	session.User.ID = userID
	err = db.WithTenantTx(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			"SELECT email, display_name FROM core.user_account WHERE id = $1",
			userID,
		).Scan(&session.User.Email, &session.User.DisplayName)
	})
	if err != nil {
		return Session{}, fmt.Errorf("cargar sesión: %w", err)
	}
	return session, nil
}

// RevokeSession marca la sesión actual como revocada. Es idempotente.
func (s *Service) RevokeSession(ctx context.Context, userID uuid.UUID, tokenHash string) error {
	if tokenHash == "" {
		return nil
	}
	return db.WithTenantTx(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			"UPDATE core.auth_session SET revoked_at = now() WHERE token_hash = $1 AND revoked_at IS NULL",
			tokenHash,
		)
		return err
	})
}

// Organizations lista las organizaciones a las que pertenece el usuario.
func (s *Service) Organizations(ctx context.Context, userID uuid.UUID) ([]Organization, error) {
	orgs := make([]Organization, 0, 2)
	err := db.WithTenantTx(ctx, s.Pool, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT o.slug, o.name, m.role
			 FROM core.organization o
			 JOIN core.membership m ON m.org_id = o.id
			 WHERE m.user_id = $1
			 ORDER BY o.name`,
			userID,
		)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var org Organization
			if err := rows.Scan(&org.Slug, &org.Name, &org.Role); err != nil {
				return err
			}
			orgs = append(orgs, org)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar organizaciones: %w", err)
	}
	return orgs, nil
}
