package main

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type cycleSchedule struct {
	db     *pgxpool.Pool
	issuer string
}

// O agendamento permanece no PostgreSQL. Ao iniciar de novo, a API processa
// também as aberturas que venceram enquanto o serviço estava desligado.
func (api cycleSchedule) runCycleSchedule(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		for ctx.Err() == nil {
			processed, err := api.openNextScheduled(ctx)
			if err != nil && ctx.Err() == nil {
				log.Printf("falha ao abrir ciclo agendado (%T)", err)
			}
			if !processed || err != nil {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (api cycleSchedule) openNextScheduled(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		c := cycleState{Native: api.issuer != ""}
		var digest string
		err := tx.QueryRow(ctx, `SELECT c.id,c.organization_id,COALESCE(e.package_digest,''),c.response_deadline_at>clock_timestamp() FROM rumo.cycles c
            JOIN rumo.instrument_versions v ON v.id=c.instrument_version_id
            JOIN rumo.instruments i ON i.id=v.instrument_id
            LEFT JOIN rumo.native_method_editions e ON e.published_version=v.id
            WHERE c.status='scheduled' AND c.mode='official' AND c.scheduled_start_at<=clock_timestamp()
                AND (($1='' AND i.code='copsoq-ii-br-demo') OR ($1<>'' AND e.issuer=$1))
            ORDER BY c.scheduled_start_at,c.id LIMIT 1 FOR UPDATE OF c SKIP LOCKED`, api.issuer).Scan(&c.ID, &c.Org, &digest, &c.FutureDeadline)
		if err != nil {
			return err
		}
		if c.Native {
			pkg, e := currentNativePackage()
			if e != nil {
				return e
			}
			var allowed bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM rumo.company_menu($1,`+publishedMenu+`) WHERE code='ciclo' AND available)`, c.Org).Scan(&allowed); err != nil {
				return err
			}
			if !allowed || !c.FutureDeadline || digest != pkg.Digest {
				err = cycleError("Confira o prazo, o módulo e a edição antes de reagendar.")
			}
		}
		if err == nil {
			err = freezeCycle(ctx, tx, c.ID, c.Native)
		}
		if err != nil {
			var limit cycleError
			if !errors.As(err, &limit) {
				return err
			}
			// A scheduled opening may lose its capacity before the scheduled day.
			// Return it to preparation and continue processing the other tenants.
			_, err = applyCycleAction(ctx, tx, cycleState{ID: c.ID, Org: c.Org, Status: "scheduled"}, pgtype.UUID{}, "cancel-schedule", time.Time{}, pgtype.UUID{})
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO rumo.cycle_events(organization_id,cycle_id,event_type,details)
                VALUES($1,$2,'capacity-declined',jsonb_build_object('reason',$3::text))`, c.Org, c.ID, limit.Error())
			return err
		}
		if err = closeLinkedTest(ctx, tx, c, pgtype.UUID{}); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.cycle_events (organization_id,cycle_id,event_type)
            VALUES ($1,$2,'scheduled-open')`, c.Org, c.ID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
