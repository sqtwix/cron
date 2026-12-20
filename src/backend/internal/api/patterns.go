package api

import (
	"net/http"
	"strconv"

	"github.com/sqtwix/cron/src/backend/internal/pattern"
)

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		problem(w, 404, "not_found", "", "Resource not found.")
		return 0, false
	}
	return id, true
}
func (a *Server) list(w http.ResponseWriter, r *http.Request) {
	rows, err := a.store.Patterns(r.Context(), user(r))
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, rows)
}
func (a *Server) save(w http.ResponseWriter, r *http.Request) {
	var id int64
	replace := r.Method == http.MethodPut
	if replace {
		var ok bool
		id, ok = pathID(w, r)
		if !ok {
			return
		}
	}
	var input pattern.Input
	if !decode(w, r, &input) {
		return
	}
	config, err := pattern.Validate(input, replace)
	if err != nil {
		failure(w, err)
		return
	}
	if err := a.store.DirectoryReady(r.Context()); err != nil {
		failure(w, err)
		return
	}
	v, err := a.store.SavePattern(r.Context(), user(r), id, config)
	if err != nil {
		failure(w, err)
		return
	}
	status := 201
	if replace {
		status = 200
	}
	respond(w, status, v)
}
func (a *Server) toggle(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var input struct {
		Active *bool `json:"active"`
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Active == nil {
		problem(w, 422, "invalid_pattern", "active", "Active is required.")
		return
	}
	v, err := a.store.SetActive(r.Context(), user(r), id, *input.Active)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, v)
}
func (a *Server) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := a.store.DeletePattern(r.Context(), user(r), id); err != nil {
		failure(w, err)
		return
	}
	w.WriteHeader(204)
}
