package main

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgtype"
)

// The default representation is unchanged for existing callers. Both the
// lightweight list and a single item use the endpoint's own access predicate.
func cycleListQuery(w http.ResponseWriter, r *http.Request) (cycle pgtype.UUID, index, ok bool) {
	query := r.URL.Query()
	if query.Has("cycle") && cycle.Scan(query.Get("cycle")) != nil {
		http.Error(w, "Identificador de ciclo inválido.", http.StatusBadRequest)
		return cycle, false, false
	}
	switch query.Get("view") {
	case "index":
		return cycle, true, true
	case "":
		return cycle, false, true
	default:
		http.Error(w, "Visão de ciclos inválida.", http.StatusBadRequest)
		return cycle, false, false
	}
}
