package db_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/local/kipugrid-api/internal/db"
)

var setupOnce sync.Once
var setupErr error

type fixtures struct {
	orgA, orgB       uuid.UUID
	userA, userB     uuid.UUID
	entityA, entityB uuid.UUID
	rowsA, rowsB     []uuid.UUID
}

func requireEnv(t *testing.T) (adminURL, appURL string) {
	t.Helper()
	adminURL = os.Getenv("TEST_ADMIN_DATABASE_URL")
	appURL = os.Getenv("TEST_APP_DATABASE_URL")
	if adminURL == "" || appURL == "" {
		t.Skip("tests de integración omitidos: define TEST_ADMIN_DATABASE_URL y TEST_APP_DATABASE_URL")
	}
	return adminURL, appURL
}

func setupSchema(t *testing.T, adminURL, appURL string) {
	t.Helper()
	setupOnce.Do(func() {
		adminCfg := configFromURL(t, adminURL)
		appCfg := configFromURL(t, appURL)
		migrationsDir, err := filepath.Abs(filepath.Join("..", "..", "..", "migrations"))
		if err != nil {
			setupErr = err
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		setupErr = db.ApplyMigrations(ctx, adminCfg, appCfg.User, appCfg.Password, migrationsDir)
	})
	if setupErr != nil {
		t.Fatalf("no se pudieron aplicar las migraciones: %v", setupErr)
	}
}

func configFromURL(t *testing.T, raw string) db.Config {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("URL de base de datos inválida: %v", err)
	}
	password := ""
	if parsed.User != nil {
		password, _ = parsed.User.Password()
	}
	port, _ := strconv.Atoi(parsed.Port())
	if port == 0 {
		port = 5432
	}
	sslMode := parsed.Query().Get("sslmode")
	if sslMode == "" {
		sslMode = "disable"
	}
	return db.Config{
		Host:     parsed.Hostname(),
		Port:     port,
		Name:     strings.TrimPrefix(parsed.Path, "/"),
		User:     parsed.User.Username(),
		Password: password,
		SSLMode:  sslMode,
	}
}

func newPool(t *testing.T, rawURL string) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, rawURL)
	if err != nil {
		t.Fatalf("crear pool: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("la base de datos no responde: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func createFixtures(t *testing.T, adminURL string) fixtures {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("conectar como administrador: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })

	suffix := strings.ToLower(strings.ReplaceAll(uuid.NewString()[:8], "-", ""))
	fx := fixtures{}

	mustScan := func(destination any, query string, args ...any) {
		t.Helper()
		if err := conn.QueryRow(ctx, query, args...).Scan(destination); err != nil {
			t.Fatalf("consulta de fixture: %v\nSQL: %s", err, query)
		}
	}
	mustScan(&fx.orgA, `INSERT INTO core.organization (slug, name) VALUES ($1,$2) RETURNING id`, "org-a-"+suffix, "Organización A")
	mustScan(&fx.orgB, `INSERT INTO core.organization (slug, name) VALUES ($1,$2) RETURNING id`, "org-b-"+suffix, "Organización B")
	mustScan(&fx.userA, `INSERT INTO core.user_account (email, display_name, password_hash) VALUES ($1,$2,'x') RETURNING id`, "a-"+suffix+"@kipugrid.test", "Usuario A")
	mustScan(&fx.userB, `INSERT INTO core.user_account (email, display_name, password_hash) VALUES ($1,$2,'x') RETURNING id`, "b-"+suffix+"@kipugrid.test", "Usuario B")
	if _, err := conn.Exec(ctx, `INSERT INTO core.membership (user_id, org_id, role) VALUES ($1,$2,'admin'), ($3,$4,'admin')`,
		fx.userA, fx.orgA, fx.userB, fx.orgB); err != nil {
		t.Fatalf("crear membresías: %v", err)
	}
	mustScan(&fx.entityA, `INSERT INTO core.entity_def (org_id, slug, label) VALUES ($1,'registros','Registros A') RETURNING id`, fx.orgA)
	mustScan(&fx.entityB, `INSERT INTO core.entity_def (org_id, slug, label) VALUES ($1,'registros','Registros B') RETURNING id`, fx.orgB)
	if _, err := conn.Exec(ctx,
		`INSERT INTO core.field_def (org_id, entity_id, key, label, data_type, config_json) VALUES
		 ($1,$2,'nombre','Nombre','text','{"required":true}'),
		 ($3,$4,'nombre','Nombre','text','{"required":true}')`,
		fx.orgA, fx.entityA, fx.orgB, fx.entityB); err != nil {
		t.Fatalf("crear campos: %v", err)
	}
	if _, err := conn.Exec(ctx,
		`INSERT INTO core.view_def (org_id, entity_id, name, kind) VALUES ($1,$2,'Listado','grid'), ($3,$4,'Listado','grid')`,
		fx.orgA, fx.entityA, fx.orgB, fx.entityB); err != nil {
		t.Fatalf("crear vistas: %v", err)
	}
	for i := 0; i < 3; i++ {
		var id uuid.UUID
		mustScan(&id, `INSERT INTO core.record_entry (org_id, entity_id, payload) VALUES ($1,$2,$3) RETURNING id`,
			fx.orgA, fx.entityA, fmt.Sprintf(`{"nombre":"A-%d"}`, i))
		fx.rowsA = append(fx.rowsA, id)
		mustScan(&id, `INSERT INTO core.record_entry (org_id, entity_id, payload) VALUES ($1,$2,$3) RETURNING id`,
			fx.orgB, fx.entityB, fmt.Sprintf(`{"nombre":"B-%d"}`, i))
		fx.rowsB = append(fx.rowsB, id)
	}

	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, _ = conn.Exec(cleanupCtx, "DELETE FROM core.organization WHERE id = ANY($1)", []uuid.UUID{fx.orgA, fx.orgB})
		_, _ = conn.Exec(cleanupCtx, "DELETE FROM core.user_account WHERE id = ANY($1)", []uuid.UUID{fx.userA, fx.userB})
	})
	return fx
}

func TestRolAppSinPrivilegios(t *testing.T) {
	adminURL, appURL := requireEnv(t)
	setupSchema(t, adminURL, appURL)
	pool := newPool(t, appURL)
	ctx := context.Background()

	var super, bypass, createDB, createRole, login bool
	if err := pool.QueryRow(ctx,
		"SELECT rolsuper, rolbypassrls, rolcreatedb, rolcreaterole, rolcanlogin FROM pg_roles WHERE rolname = current_user",
	).Scan(&super, &bypass, &createDB, &createRole, &login); err != nil {
		t.Fatalf("consultar atributos del rol: %v", err)
	}
	if super || bypass || createDB || createRole {
		t.Fatalf("kipu_app tiene privilegios indebidos: super=%v bypass=%v createdb=%v createrole=%v", super, bypass, createDB, createRole)
	}
	if !login {
		t.Fatal("kipu_app debe poder iniciar sesión")
	}

	var owned int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_class c
		 JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = 'core' AND c.relkind = 'r'
		   AND c.relowner = (SELECT oid FROM pg_roles WHERE rolname = current_user)`,
	).Scan(&owned); err != nil {
		t.Fatalf("consultar propiedad de tablas: %v", err)
	}
	if owned != 0 {
		t.Fatalf("kipu_app es dueño de %d tablas de core", owned)
	}
}

func TestSinContextoNoDevuelveFilas(t *testing.T) {
	adminURL, appURL := requireEnv(t)
	setupSchema(t, adminURL, appURL)
	pool := newPool(t, appURL)
	ctx := context.Background()

	for _, table := range []string{"record_entry", "organization", "membership", "user_account", "auth_session", "entity_def"} {
		var count int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM core."+table).Scan(&count); err != nil {
			t.Fatalf("contar %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("sin contexto de usuario, core.%s devolvió %d filas", table, count)
		}
	}
}

func TestAislamientoEntreOrganizaciones(t *testing.T) {
	adminURL, appURL := requireEnv(t)
	setupSchema(t, adminURL, appURL)
	fx := createFixtures(t, adminURL)
	pool := newPool(t, appURL)
	ctx := context.Background()

	err := db.WithTenantTx(ctx, pool, fx.userA, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT id, org_id, entity_id FROM core.record_entry ORDER BY id")
		if err != nil {
			return err
		}
		count := 0
		for rows.Next() {
			var id, orgID, entityID uuid.UUID
			if err := rows.Scan(&id, &orgID, &entityID); err != nil {
				rows.Close()
				return err
			}
			if orgID != fx.orgA {
				rows.Close()
				t.Fatalf("el usuario A vio una fila de la organización %s", orgID)
			}
			if entityID != fx.entityA {
				rows.Close()
				t.Fatalf("el usuario A vio una fila de la entidad %s", entityID)
			}
			count++
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if count != len(fx.rowsA) {
			t.Fatalf("el usuario A vio %d filas, se esperaban %d", count, len(fx.rowsA))
		}

		var visible int
		if err := tx.QueryRow(ctx,
			"SELECT count(*) FROM core.record_entry WHERE org_id = $1", fx.orgB,
		).Scan(&visible); err != nil {
			return err
		}
		if visible != 0 {
			t.Fatalf("el usuario A pudo leer %d filas de B con filtro explícito", visible)
		}

		for _, query := range []string{
			"SELECT count(*) FROM core.entity_def WHERE org_id = $1",
			"SELECT count(*) FROM core.field_def WHERE org_id = $1",
			"SELECT count(*) FROM core.view_def WHERE org_id = $1",
			"SELECT count(*) FROM core.record_entry WHERE org_id = $1",
		} {
			if err := tx.QueryRow(ctx, query, fx.orgB).Scan(&visible); err != nil {
				return err
			}
			if visible != 0 {
				t.Fatalf("el usuario A vio datos de B con la consulta %q", query)
			}
		}

		// No puede modificar filas de B.
		tag, err := tx.Exec(ctx, "UPDATE core.record_entry SET payload = '{\"nombre\":\"hackeado\"}' WHERE id = $1", fx.rowsB[0])
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			t.Fatalf("el usuario A modificó %d filas de B", tag.RowsAffected())
		}

		// Su identidad y membresías también están acotadas.
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM core.user_account").Scan(&visible); err != nil {
			return err
		}
		if visible != 1 {
			t.Fatalf("el usuario A vio %d cuentas, se esperaba 1", visible)
		}
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM core.membership").Scan(&visible); err != nil {
			return err
		}
		if visible != 1 {
			t.Fatalf("el usuario A vio %d membresías, se esperaba 1", visible)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("transacción del usuario A: %v", err)
	}

	// No puede insertar en la organización B: la política WITH CHECK lo impide.
	insertErr := db.WithTenantTx(ctx, pool, fx.userA, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			"INSERT INTO core.record_entry (org_id, entity_id, payload) VALUES ($1,$2,'{\"nombre\":\"x\"}')",
			fx.orgB, fx.entityB,
		)
		return err
	})
	if insertErr == nil {
		t.Fatal("el usuario A pudo insertar una fila en la organización B")
	}

	// Verificación simétrica desde B.
	err = db.WithTenantTx(ctx, pool, fx.userB, func(tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM core.record_entry").Scan(&count); err != nil {
			return err
		}
		if count != len(fx.rowsB) {
			t.Fatalf("el usuario B vio %d filas, se esperaban %d", count, len(fx.rowsB))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("transacción del usuario B: %v", err)
	}
}

func TestConcurrenciaSinCruces(t *testing.T) {
	adminURL, appURL := requireEnv(t)
	setupSchema(t, adminURL, appURL)
	fx := createFixtures(t, adminURL)
	pool := newPool(t, appURL)
	ctx := context.Background()

	const workers = 40
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			userID, orgID, expected := fx.userA, fx.orgA, len(fx.rowsA)
			if index%2 == 1 {
				userID, orgID, expected = fx.userB, fx.orgB, len(fx.rowsB)
			}
			err := db.WithTenantTx(ctx, pool, userID, func(tx pgx.Tx) error {
				rows, err := tx.Query(ctx, "SELECT org_id FROM core.record_entry")
				if err != nil {
					return err
				}
				defer rows.Close()
				count := 0
				for rows.Next() {
					var seen uuid.UUID
					if err := rows.Scan(&seen); err != nil {
						return err
					}
					if seen != orgID {
						return fmt.Errorf("fuga de contexto: se esperaba %s y llegó %s", orgID, seen)
					}
					count++
				}
				if err := rows.Err(); err != nil {
					return err
				}
				if count != expected {
					return fmt.Errorf("se esperaban %d filas y llegaron %d", expected, count)
				}
				// Comprobar también el contexto dentro de la transacción.
				var current string
				if err := tx.QueryRow(ctx, "SELECT current_setting('app.current_user_id', true)").Scan(&current); err != nil {
					return err
				}
				if current != userID.String() {
					return fmt.Errorf("contexto filtrado: %s != %s", current, userID)
				}
				return nil
			})
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("error de concurrencia: %v", err)
	}
}

func TestTenantTxExigeUsuario(t *testing.T) {
	_, appURL := requireEnv(t)
	pool := newPool(t, appURL)
	called := false
	err := db.WithTenantTx(context.Background(), pool, uuid.Nil, func(tx pgx.Tx) error {
		called = true
		return nil
	})
	if !errors.Is(err, db.ErrMissingTenant) {
		t.Fatalf("se esperaba ErrMissingTenant, llegó %v", err)
	}
	if called {
		t.Fatal("la función no debe ejecutarse sin usuario")
	}
}

func TestTenantTxRollback(t *testing.T) {
	adminURL, appURL := requireEnv(t)
	setupSchema(t, adminURL, appURL)
	fx := createFixtures(t, adminURL)
	pool := newPool(t, appURL)
	ctx := context.Background()

	sentinel := errors.New("fallo simulado")
	err := db.WithTenantTx(ctx, pool, fx.userA, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			"INSERT INTO core.record_entry (org_id, entity_id, payload) VALUES ($1,$2,'{\"nombre\":\"temporal\"}')",
			fx.orgA, fx.entityA,
		); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("se esperaba el error centinela, llegó %v", err)
	}

	var count int
	err = db.WithTenantTx(ctx, pool, fx.userA, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM core.record_entry").Scan(&count)
	})
	if err != nil {
		t.Fatalf("contar filas: %v", err)
	}
	if count != len(fx.rowsA) {
		t.Fatalf("el rollback dejó %d filas, se esperaban %d", count, len(fx.rowsA))
	}
}
