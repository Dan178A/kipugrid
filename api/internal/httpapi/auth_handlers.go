package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/local/kipugrid-api/internal/auth"
)

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
}

type organizationResponse struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	Role string `json:"role"`
}

type sessionResponse struct {
	User          userResponse           `json:"user"`
	Organizations []organizationResponse `json:"organizations"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var request loginRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	email := trimLower(request.Email)
	if email == "" || request.Password == "" {
		writeError(w, http.StatusBadRequest, "invalid_credentials", "correo y contraseña son obligatorios")
		return
	}

	user, err := s.Auth.Authenticate(r.Context(), email, request.Password)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) || errors.Is(err, auth.ErrInactiveUser) {
			writeError(w, http.StatusUnauthorized, "invalid_credentials", "correo o contraseña incorrectos")
			return
		}
		s.internalError(w, r, "autenticar", err)
		return
	}

	token, expiresAt, err := s.Auth.CreateSession(r.Context(), user.ID)
	if err != nil {
		s.internalError(w, r, "crear sesión", err)
		return
	}
	s.setSessionCookie(w, token, expiresAt)

	orgs, err := s.Auth.Organizations(r.Context(), user.ID)
	if err != nil {
		s.internalError(w, r, "listar organizaciones", err)
		return
	}
	writeJSON(w, http.StatusOK, buildSessionResponse(user, orgs))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	identity, ok := identityFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "se requiere iniciar sesión")
		return
	}
	if err := s.Auth.RevokeSession(r.Context(), identity.User.ID, identity.TokenHash); err != nil {
		s.internalError(w, r, "revocar sesión", err)
		return
	}
	clearSessionCookie(w, s.CookieSecure)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	identity, ok := identityFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "se requiere iniciar sesión")
		return
	}
	orgs, err := s.Auth.Organizations(r.Context(), identity.User.ID)
	if err != nil {
		s.internalError(w, r, "listar organizaciones", err)
		return
	}
	writeJSON(w, http.StatusOK, buildSessionResponse(identity.User, orgs))
}

func buildSessionResponse(user auth.User, orgs []auth.Organization) sessionResponse {
	response := sessionResponse{
		User: userResponse{
			ID:          user.ID.String(),
			Email:       user.Email,
			DisplayName: user.DisplayName,
		},
		Organizations: make([]organizationResponse, 0, len(orgs)),
	}
	for _, org := range orgs {
		response.Organizations = append(response.Organizations, organizationResponse{
			Slug: org.Slug,
			Name: org.Name,
			Role: org.Role,
		})
	}
	return response
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, expiresAt time.Time) {
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  expiresAt,
		MaxAge:   maxAge,
	})
}

func clearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}
