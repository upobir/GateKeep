package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"gatekeep/internal/vault"
)

func (s *Server) requireSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.vault == nil || !s.vault.Valid(sessionToken(r)) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "locked"})
			return
		}
		next(w, r)
	}
}

func (s *Server) handleAuth(w http.ResponseWriter, r *http.Request) {
	if s.vault == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database is unavailable"})
		return
	}
	status, err := s.vault.Status(r.Context(), sessionToken(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read lock state"})
		return
	}
	body := map[string]any{
		"state":                 status.State,
		"unlockDurationSeconds": status.UnlockDurationSeconds,
		"databasePath":          s.store.Path(),
	}
	if status.State == "unlocked" {
		body["expiresAt"] = status.ExpiresAt.UTC().Format(time.RFC3339Nano)
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if s.vault == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database is unavailable"})
		return
	}
	var body struct {
		Password string `json:"password"`
		Confirm  string `json:"confirm"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	session, err := s.vault.Setup(r.Context(), body.Password, body.Confirm)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	// Any other tab held the previous token, which has just stopped working.
	s.hub.Publish("auth", `{"state":"session"}`)
	writeSession(w, session)
}

func (s *Server) handleUnlock(w http.ResponseWriter, r *http.Request) {
	if s.vault == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database is unavailable"})
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	session, err := s.vault.Unlock(r.Context(), body.Password)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	// Any other tab held the previous token, which has just stopped working.
	s.hub.Publish("auth", `{"state":"session"}`)
	writeSession(w, session)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	if s.vault == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database is unavailable"})
		return
	}
	var body struct {
		Current  string `json:"current"`
		Password string `json:"password"`
		Confirm  string `json:"confirm"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	s.secretsMu.Lock()
	err := s.vault.ChangePassword(r.Context(), body.Current, body.Password, body.Confirm)
	s.secretsMu.Unlock()
	if err != nil {
		var changed *vault.ChangedError
		switch {
		case errors.As(err, &changed):
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		case errors.Is(err, vault.ErrPasswordShort), errors.Is(err, vault.ErrPasswordMatch), errors.Is(err, vault.ErrNotSetup):
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		case errors.Is(err, vault.ErrWrongPassword), errors.Is(err, vault.ErrLocked):
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		default:
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not update password"})
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"state": "unlocked"})
}

func (s *Server) handleLock(w http.ResponseWriter, r *http.Request) {
	if s.vault != nil {
		s.vault.Lock()
	}
	s.hub.Publish("auth", `{"state":"locked"}`)
	writeJSON(w, http.StatusOK, map[string]string{"state": "locked"})
}

func (s *Server) handleUnlockDuration(w http.ResponseWriter, r *http.Request) {
	if s.vault == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database is unavailable"})
		return
	}
	var body struct {
		Seconds int `json:"seconds"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	err := s.vault.SetUnlockDuration(r.Context(), time.Duration(body.Seconds)*time.Second)
	if errors.Is(err, vault.ErrUnlockDuration) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save unlock duration"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"unlockDurationSeconds": body.Seconds})
}

func (s *Server) watchSession(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s.vault != nil && s.vault.Expire() {
				s.hub.Publish("auth", `{"state":"locked"}`)
			}
		}
	}
}

func writeVaultError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, vault.ErrPasswordShort), errors.Is(err, vault.ErrPasswordMatch), errors.Is(err, vault.ErrNotSetup):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, vault.ErrWrongPassword):
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
	case errors.Is(err, vault.ErrAlreadySetup):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not unlock"})
	}
}

// sessionToken reads the token from the Authorization header.
// The UI keeps it in page memory, so no other page or port receives it.
func sessionToken(r *http.Request) string {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return token
}

func writeSession(w http.ResponseWriter, session vault.Session) {
	writeJSON(w, http.StatusOK, map[string]string{"state": "unlocked", "token": session.Token})
}

func readJSON(w http.ResponseWriter, r *http.Request, dest any) bool {
	return readJSONLimit(w, r, dest, 4096)
}

func readJSONLimit(w http.ResponseWriter, r *http.Request, dest any, limit int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dest); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
