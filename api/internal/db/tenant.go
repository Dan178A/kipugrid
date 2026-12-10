package db

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrMissingTenant se devuelve cuando se intenta abrir una transacción de tenant
// sin un identificador de usuario válido. Nunca se debe ejecutar una consulta con
// contexto vacío: la política RLS devolvería cero filas y, peor aún, ocultaría un
// error de programación.
var ErrMissingTenant = errors.New("se requiere un usuario válido para abrir la transacción de tenant")

// WithTenantTx abre una transacción, fija `app.current_user_id` de forma local a
// la transacción (SET LOCAL a través de set_config(..., true)) y ejecuta fn.
//
// La configuración es local a la transacción y a su conexión: dos peticiones
// concurrentes de organizaciones distintas usan conexiones distintas del pool y
// no comparten el contexto. Al terminar (commit o rollback) PostgreSQL limpia el
// ajuste, por lo que una conexión reutilizada nunca hereda el usuario anterior.
//
// Si fn devuelve error, la transacción se revierte. Si el contexto se cancela, el
// rollback también se ejecuta.
func WithTenantTx(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, fn func(pgx.Tx) error) error {
	if pool == nil {
		return errors.New("pool de conexiones nil")
	}
	if userID == uuid.Nil {
		return ErrMissingTenant
	}

	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	// Un rollback después de un commit correcto devuelve ErrTxClosed y se ignora.
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	if _, err := tx.Exec(ctx,
		"SELECT set_config('app.current_user_id', $1, true)",
		userID.String(),
	); err != nil {
		return err
	}

	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
