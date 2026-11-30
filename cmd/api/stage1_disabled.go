//go:build !rumo_demo

package main

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func mountStageOne(_ chi.Router, _ *pgxpool.Pool, _ string) {}
