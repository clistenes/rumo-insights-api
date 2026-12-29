package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func readJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	return readLimitedJSON(w, r, target, 8192)
}

func writeOne(w http.ResponseWriter, status int, item any, err error) {
	if err != nil {
		apiError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(item)
}

func cycleFailure(w http.ResponseWriter, err error) {
	var conflict cycleError
	if errors.As(err, &conflict) {
		http.Error(w, conflict.Error(), http.StatusConflict)
		return
	}
	apiError(w, err)
}

func apiError(w http.ResponseWriter, err error) {
	var dbError *pgconn.PgError
	switch {
	case errors.Is(err, context.Canceled):
		// Browsers cancel in-flight requests when changing views. Record the
		// conventional 499 for access logs without reporting a database error.
		const clientClosedRequest = 499
		http.Error(w, "Operação cancelada.", clientClosedRequest)
	case errors.Is(err, errIndividualSession):
		authFailure(w)
	case errors.Is(err, pgx.ErrNoRows):
		http.Error(w, "Recurso indisponível para este perfil.", http.StatusNotFound)
	case errors.As(err, &dbError) && dbError.Code == "23505":
		http.Error(w, "Já existe um registro com esses dados.", http.StatusConflict)
	default:
		log.Printf("database operation failed (%T)", err)
		http.Error(w, "Não foi possível concluir a operação.", http.StatusInternalServerError)
	}
}

func routeID(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if err := id.Scan(chi.URLParam(r, "id")); err != nil {
		http.Error(w, "Identificador inválido.", http.StatusBadRequest)
		return id, false
	}
	return id, true
}

func cycleRouteID(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if id.Scan(chi.URLParam(r, "cycleID")) != nil {
		http.Error(w, "Identificador de ciclo inválido.", http.StatusBadRequest)
		return id, false
	}
	return id, true
}
