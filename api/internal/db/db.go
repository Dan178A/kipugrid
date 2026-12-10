// Package db centraliza el acceso a PostgreSQL: la creación del pool de conexiones,
// el contexto de usuario por transacción (WithTenantTx) y la aplicación de migraciones.
package db

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Config describe los datos de conexión a la base de datos.
type Config struct {
	Host     string
	Port     int
	Name     string
	User     string
	Password string
	// SSLMode se pasa tal cual a libpq (disable, require, verify-full...).
	SSLMode string
}

// ConnString construye la URL de conexión con la contraseña codificada como URL.
func (c Config) ConnString() string {
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.User, c.Password),
		Host:   net.JoinHostPort(c.Host, strconv.Itoa(c.Port)),
		Path:   c.Name,
	}
	q := u.Query()
	q.Set("sslmode", c.SSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}

// NewPool abre el pool de conexiones y comprueba que la base de datos responde.
func NewPool(ctx context.Context, cfg Config) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.ConnString())
	if err != nil {
		return nil, fmt.Errorf("configuración de conexión inválida: %w", err)
	}
	poolCfg.MaxConns = 10
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("crear pool de conexiones: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("la base de datos no responde: %w", err)
	}
	return pool, nil
}

// Connect abre una conexión dedicada (para migrar o sembrar datos).
func Connect(ctx context.Context, cfg Config) (*pgx.Conn, error) {
	conn, err := pgx.Connect(ctx, cfg.ConnString())
	if err != nil {
		return nil, fmt.Errorf("conectar a la base de datos: %w", err)
	}
	return conn, nil
}

// ErrNoRows indica que una consulta no devolvió ninguna fila.
var ErrNoRows = pgx.ErrNoRows

// IsNoRows informa si el error corresponde a una consulta sin filas.
func IsNoRows(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}
