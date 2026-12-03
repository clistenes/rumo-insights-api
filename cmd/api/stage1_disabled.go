//go:build !rumo_demo

package main

import (
	"context"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func mountDemo(_ context.Context, _ chi.Router, _ *pgxpool.Pool, _ string) {}
