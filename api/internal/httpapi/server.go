// Package httpapi expone la API HTTP v1. Toda identidad se deriva de la sesión
// firmada en servidor; nunca se acepta un user_id u org_id enviado por el cliente.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/local/kipugrid-api/internal/auth"
	"github.com/local/kipugrid-api/internal/catalog"
	"github.com/local/kipugrid-api/internal/db"
)

// SessionCookieName es el nombre de la cookie de sesión HttpOnly.
const SessionCookieName = "kipu_session"

type ctxKey int

const (
	identityKey ctxKey = iota
	orgKey
)

// Server agrupa las dependencias de la API.
type Server struct {
	Pool           *pgxpool.Pool
	Auth           *auth.Service
	CookieSecure   bool
	AllowedOrigins []string
	Logger         *slog.Logger
}

// New construye el servidor HTTP.
func New(pool *pgxpool.Pool, authService *auth.Service, cookieSecure bool, allowedOrigins []string, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		Pool:           pool,
		Auth:           authService,
		CookieSecure:   cookieSecure,
		AllowedOrigins: allowedOrigins,
		Logger:         logger,
	}
}

// Handler devuelve el router completo con middlewares.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(s.cors)
	r.Use(s.requestLogger)

	r.Get("/health", s.health)

	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/login", s.login)

		r.Group(func(r chi.Router) {
			r.Use(s.withAuth)
			r.Get("/auth/me", s.me)
			r.Post("/auth/logout", s.logout)

			r.Route("/orgs/{orgSlug}", func(r chi.Router) {
				r.Use(s.withOrg)
				r.Get("/catalog", s.getCatalog)
				r.Get("/entities/{entitySlug}/rows", s.listRows)
				r.Post("/entities/{entitySlug}/rows", s.createRow)
				r.Patch("/entities/{entitySlug}/rows/{rowID}", s.patchRow)
				r.Post("/studio/entities", s.upsertEntity)
			})
		})
	})

	return r
}

type identityContext struct {
	User      auth.User
	TokenHash string
}

func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(SessionCookieName)
		if err != nil || cookie.Value == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "se requiere iniciar sesión")
			return
		}
		session, err := s.Auth.ResolveSession(r.Context(), cookie.Value)
		if err != nil {
			clearSessionCookie(w, s.CookieSecure)
			writeError(w, http.StatusUnauthorized, "unauthorized", "la sesión no es válida o expiró")
			return
		}
		ctx := context.WithValue(r.Context(), identityKey, identityContext{
			User:      session.User,
			TokenHash: session.TokenHash,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) withOrg(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, ok := identityFrom(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized", "se requiere iniciar sesión")
			return
		}
		slug := strings.TrimSpace(chi.URLParam(r, "orgSlug"))
		var org catalog.Org
		err := db.WithTenantTx(r.Context(), s.Pool, identity.User.ID, func(tx pgx.Tx) error {
			resolved, err := catalog.LoadOrg(r.Context(), tx, identity.User.ID, slug)
			if err != nil {
				return err
			}
			org = resolved
			return nil
		})
		if err != nil {
			if isNotFound(err) {
				writeError(w, http.StatusNotFound, "not_found", "organización no encontrada")
				return
			}
			s.internalError(w, r, "resolver organización", err)
			return
		}
		ctx := context.WithValue(r.Context(), orgKey, org)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func identityFrom(ctx context.Context) (identityContext, bool) {
	identity, ok := ctx.Value(identityKey).(identityContext)
	return identity, ok
}

func orgFrom(ctx context.Context) (catalog.Org, bool) {
	org, ok := ctx.Value(orgKey).(catalog.Org)
	return org, ok
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Pool.Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "la base de datos no responde")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "kipugrid-api"})
}

func (s *Server) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		s.Logger.Info("http",
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.Status(),
			"bytes", ww.BytesWritten(),
			"duration_ms", time.Since(start).Milliseconds(),
			"request_id", middleware.GetReqID(r.Context()),
		)
	})
}

func (s *Server) cors(next http.Handler) http.Handler {
	allowed := make(map[string]bool, len(s.AllowedOrigins))
	for _, origin := range s.AllowedOrigins {
		allowed[strings.TrimRight(origin, "/")] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimRight(r.Header.Get("Origin"), "/")
		if origin != "" && allowed[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.Header().Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) internalError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	s.Logger.Error("error interno", "operation", operation, "error", err, "request_id", middleware.GetReqID(r.Context()))
	writeError(w, http.StatusInternalServerError, "internal_error", "error interno del servidor")
}
