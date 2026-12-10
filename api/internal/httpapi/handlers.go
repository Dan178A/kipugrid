package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/local/kipugrid-api/internal/catalog"
	"github.com/local/kipugrid-api/internal/db"
	"github.com/local/kipugrid-api/internal/query"
	"github.com/local/kipugrid-api/internal/records"
)

func (s *Server) getCatalog(w http.ResponseWriter, r *http.Request) {
	identity, org := mustContext(w, r)
	if identity == nil || org == nil {
		return
	}
	var result *catalog.Catalog
	err := db.WithTenantTx(r.Context(), s.Pool, identity.User.ID, func(tx pgx.Tx) error {
		loaded, err := catalog.Load(r.Context(), tx, identity.User.ID, org.Slug)
		if err != nil {
			return err
		}
		result = loaded
		return nil
	})
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "not_found", "organización no encontrada")
			return
		}
		s.internalError(w, r, "cargar catálogo", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) listRows(w http.ResponseWriter, r *http.Request) {
	identity, org := mustContext(w, r)
	if identity == nil || org == nil {
		return
	}
	entitySlug := strings.TrimSpace(chi.URLParam(r, "entitySlug"))
	params := r.URL.Query()

	limit, err := query.ParseLimit(params.Get("limit"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query", err.Error())
		return
	}
	cursor, err := query.ParseCursor(params.Get("cursor"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query", err.Error())
		return
	}

	var page records.Page
	err = db.WithTenantTx(r.Context(), s.Pool, identity.User.ID, func(tx pgx.Tx) error {
		entity, err := catalog.LoadEntity(r.Context(), tx, org.ID, entitySlug)
		if err != nil {
			return err
		}
		types := entity.FieldTypes()
		sorts, err := query.ParseSort(params.Get("sort"), types)
		if err != nil {
			return err
		}
		filters, err := query.ParseFilter(params.Get("filter"), types)
		if err != nil {
			return err
		}
		page, err = records.List(r.Context(), tx, org.ID, entity.ID, *entity, query.Query{
			Limit:  limit,
			Sort:   sorts,
			Filter: filters,
			Cursor: cursor,
		})
		return err
	})
	if err != nil {
		switch {
		case isNotFound(err):
			writeError(w, http.StatusNotFound, "not_found", "entidad no encontrada")
		case errors.Is(err, query.ErrInvalidQuery):
			writeError(w, http.StatusBadRequest, "invalid_query", err.Error())
		case errors.Is(err, records.ErrValidation):
			writeError(w, http.StatusBadRequest, "invalid_payload", err.Error())
		default:
			s.internalError(w, r, "listar filas", err)
		}
		return
	}
	writeJSON(w, http.StatusOK, page)
}

type rowPayloadRequest struct {
	Payload map[string]any `json:"payload"`
}

func (s *Server) createRow(w http.ResponseWriter, r *http.Request) {
	identity, org := mustContext(w, r)
	if identity == nil || org == nil {
		return
	}
	entitySlug := strings.TrimSpace(chi.URLParam(r, "entitySlug"))
	var request rowPayloadRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}

	var row records.Row
	err := db.WithTenantTx(r.Context(), s.Pool, identity.User.ID, func(tx pgx.Tx) error {
		entity, err := catalog.LoadEntity(r.Context(), tx, org.ID, entitySlug)
		if err != nil {
			return err
		}
		row, err = records.Insert(r.Context(), tx, org.ID, entity.ID, identity.User.ID, *entity, request.Payload)
		return err
	})
	if err != nil {
		switch {
		case isNotFound(err):
			writeError(w, http.StatusNotFound, "not_found", "entidad no encontrada")
		case errors.Is(err, records.ErrValidation):
			writeError(w, http.StatusBadRequest, "invalid_payload", err.Error())
		default:
			s.internalError(w, r, "crear fila", err)
		}
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"row": row})
}

func (s *Server) patchRow(w http.ResponseWriter, r *http.Request) {
	identity, org := mustContext(w, r)
	if identity == nil || org == nil {
		return
	}
	entitySlug := strings.TrimSpace(chi.URLParam(r, "entitySlug"))
	rowID, err := uuid.Parse(chi.URLParam(r, "rowID"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_row", "identificador de fila inválido")
		return
	}
	var request rowPayloadRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	if len(request.Payload) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_payload", "el payload parcial está vacío")
		return
	}

	var row records.Row
	err = db.WithTenantTx(r.Context(), s.Pool, identity.User.ID, func(tx pgx.Tx) error {
		entity, err := catalog.LoadEntity(r.Context(), tx, org.ID, entitySlug)
		if err != nil {
			return err
		}
		row, err = records.Patch(r.Context(), tx, org.ID, entity.ID, rowID, *entity, request.Payload)
		return err
	})
	if err != nil {
		switch {
		case isNotFound(err):
			writeError(w, http.StatusNotFound, "not_found", "fila o entidad no encontrada")
		case errors.Is(err, records.ErrValidation):
			writeError(w, http.StatusBadRequest, "invalid_payload", err.Error())
		default:
			s.internalError(w, r, "editar fila", err)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"row": row})
}

func (s *Server) upsertEntity(w http.ResponseWriter, r *http.Request) {
	identity, org := mustContext(w, r)
	if identity == nil || org == nil {
		return
	}
	if org.Role != "admin" {
		writeError(w, http.StatusForbidden, "forbidden", "solo un administrador puede modificar el esquema")
		return
	}
	var input catalog.EntityInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}

	var entity *catalog.Entity
	err := db.WithTenantTx(r.Context(), s.Pool, identity.User.ID, func(tx pgx.Tx) error {
		created, err := catalog.UpsertEntity(r.Context(), tx, org.ID, input)
		if err != nil {
			return err
		}
		entity = created
		return nil
	})
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "not_found", "entidad no encontrada")
			return
		}
		if errors.Is(err, catalog.ErrValidation) {
			writeError(w, http.StatusBadRequest, "invalid_entity", err.Error())
			return
		}
		s.internalError(w, r, "guardar entidad", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entity": entity})
}

// mustContext extrae identidad y organización. Si falta algo, escribe 401 y
// devuelve nils para que el handler termine.
func mustContext(w http.ResponseWriter, r *http.Request) (*identityContext, *catalog.Org) {
	identity, ok := identityFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "se requiere iniciar sesión")
		return nil, nil
	}
	org, ok := orgFrom(r.Context())
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "organización no encontrada")
		return nil, nil
	}
	return &identity, &org
}

func isNotFound(err error) bool {
	return errors.Is(err, catalog.ErrNotFound) ||
		errors.Is(err, records.ErrNotFound) ||
		errors.Is(err, pgx.ErrNoRows)
}
