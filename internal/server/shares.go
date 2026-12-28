package server

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/AutumnsGrove/parcel/internal/library"
)

// The share routes: one link per file, created on demand, optional password set or cleared with
// PATCH, and stopped with DELETE. Without a configured Worker they answer 503 not_configured.

func registerShares(mux *http.ServeMux, lib *library.Library) {
	mux.HandleFunc("POST /api/files/{id}/share", filesShareCreate(lib))
	mux.HandleFunc("PATCH /api/files/{id}/share", filesSharePassword(lib))
	mux.HandleFunc("DELETE /api/files/{id}/share", filesShareDelete(lib))
}

type shareBody struct {
	Password *string `json:"password"`
}

func filesShareCreate(lib *library.Library) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		password := ""
		// The body is optional: no body (or {}) shares without a password (D6).
		if r.ContentLength != 0 {
			var body shareBody
			if err := decodeJSON(w, r, &body); err != nil {
				fail(w, r, err)
				return
			}
			if body.Password != nil {
				password = *body.Password
			}
		}
		info, created, err := lib.CreateShare(r.Context(), r.PathValue("id"), password)
		if err != nil {
			fail(w, r, err)
			return
		}
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		writeJSON(w, status, info)
	}
}

func filesSharePassword(lib *library.Library) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body shareBody
		if err := decodeJSON(w, r, &body); err != nil {
			fail(w, r, err)
			return
		}
		if body.Password == nil {
			fail(w, r, fmt.Errorf("%w: no password field", errBadRequest))
			return
		}
		info, err := lib.SetSharePassword(r.Context(), r.PathValue("id"), *body.Password)
		if err != nil {
			fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, info)
	}
}

func filesShareDelete(lib *library.Library) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := lib.RevokeShare(r.Context(), r.PathValue("id"))
		// Stopping a share that was already stopped is not an error.
		if err != nil && !errors.Is(err, library.ErrNoShare) {
			fail(w, r, err)
			return
		}
		noStore(w)
		w.WriteHeader(http.StatusNoContent)
	}
}
