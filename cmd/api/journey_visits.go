package main

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
)

// A visit shows titles, dates and authors only. Reapply the current module and
// profile restrictions to the same event IDs every time the page is consulted.
const visibleVisitEvent = `(e.event_type IN ('journey.started','journey.activity_updated','journey.reopened','journey.structure_updated','journey.permissions_changed','journey.coordinator_updated')
 OR (e.event_type='journey.evidence_linked' AND ($3 OR rumo.journey_member_can_edit($1,$2,e.details->>'activity')))
 OR ($3 AND (e.event_type='journey.summary_generated' OR
   (e.event_type='preliminary.recorded' AND EXISTS(SELECT FROM rumo.company_menu(e.organization_id,` + publishedMenu + `) WHERE code='inventario' AND available)) OR
   (e.event_type IN ('prevention.decided','prevention.linked','plan.access_changed','plan.execution_updated')
    AND EXISTS(SELECT FROM rumo.company_menu(e.organization_id,` + publishedMenu + `) WHERE code='plano' AND available)))))`

func saveJourneyPreference(ctx context.Context, tx pgx.Tx, ac assessmentAccess, receive bool) error {
	_, err := tx.Exec(ctx, `INSERT INTO rumo.journey_preferences(organization_id,cycle_id,account_id,receive_updates)
 VALUES($1,$2,$3,$4) ON CONFLICT(cycle_id,account_id) DO UPDATE SET receive_updates=excluded.receive_updates`, ac.org, ac.cycle, ac.actor, receive)
	return err
}

func readIndividualVisit(ctx context.Context, tx pgx.Tx, ac assessmentAccess, session []byte) (json.RawMessage, error) {
	var ids []int64
	err := tx.QueryRow(ctx, `SELECT event_ids FROM rumo.individual_journey_visits WHERE cycle_id=$1 AND session_hash=$2`, ac.cycle, session).Scan(&ids)
	if err == pgx.ErrNoRows {
		// Serialize the first visit on all devices with cycle changes and with the account's cursor.
		if _, err = tx.Exec(ctx, `SELECT id FROM rumo.cycles WHERE id=$1 FOR SHARE`, ac.cycle); err != nil {
			return nil, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO rumo.journey_preferences(organization_id,cycle_id,account_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, ac.org, ac.cycle, ac.actor); err != nil {
			return nil, err
		}
		var cursor int64
		if err = tx.QueryRow(ctx, `SELECT last_event_id FROM rumo.journey_preferences WHERE cycle_id=$1 AND account_id=$2 FOR UPDATE`, ac.cycle, ac.actor).Scan(&cursor); err != nil {
			return nil, err
		}
		err = tx.QueryRow(ctx, `SELECT event_ids FROM rumo.individual_journey_visits WHERE cycle_id=$1 AND session_hash=$2`, ac.cycle, session).Scan(&ids)
		if err == pgx.ErrNoRows {
			err = tx.QueryRow(ctx, `SELECT ARRAY(SELECT e.id FROM rumo.cycle_events e WHERE e.cycle_id=$1 AND e.id>$4 AND `+visibleVisitEvent+` ORDER BY e.id DESC LIMIT 3)`, ac.cycle, ac.actor, ac.client, cursor).Scan(&ids)
			if err != nil {
				return nil, err
			}
			if len(ids) > 0 {
				if _, err = tx.Exec(ctx, `UPDATE rumo.journey_preferences SET last_event_id=$3 WHERE cycle_id=$1 AND account_id=$2`, ac.cycle, ac.actor, ids[0]); err != nil {
					return nil, err
				}
			}
			_, err = tx.Exec(ctx, `INSERT INTO rumo.individual_journey_visits(session_hash,cycle_id,event_ids) VALUES($1,$2,$3)`, session, ac.cycle, ids)
		}
	}
	if err != nil {
		return nil, err
	}
	var data json.RawMessage
	err = tx.QueryRow(ctx, `SELECT jsonb_build_object('receive',pref.receive_updates,'updates',COALESCE((SELECT jsonb_agg(jsonb_build_object(
  'event',e.event_type,'author',COALESCE(p.name,'Sistema'),'at',e.occurred_at) ORDER BY e.id DESC)
  FROM rumo.cycle_events e LEFT JOIN rumo.accounts a ON a.id=e.actor_id LEFT JOIN rumo.people p ON p.id=a.person_id
  WHERE e.cycle_id=$1 AND e.id=ANY($4::bigint[]) AND `+visibleVisitEvent+`),'[]')) FROM rumo.journey_preferences pref WHERE pref.cycle_id=$1 AND pref.account_id=$2`, ac.cycle, ac.actor, ac.client, ids).Scan(&data)
	return data, err
}
