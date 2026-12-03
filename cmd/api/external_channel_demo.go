//go:build rumo_demo

package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const channelCommercialScope = `SELECT id FROM (` + directContractScope + `) direct UNION
    SELECT a.client_id FROM rumo.portfolio_assignments a JOIN rumo.organizations o ON o.id=a.client_id
    WHERE a.partner_id IN (` + partnerManagers + `) AND a.client_id=$2 AND a.revoked_at IS NULL AND o.archived_at IS NULL`

func (api demoAPI) channelDesk(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var view json.RawMessage
	err := api.db.QueryRow(r.Context(), accessSQL+`, managers AS (`+channelCommercialScope+`), owners AS (`+clientScope+`) SELECT jsonb_build_object(
        'manager',EXISTS(SELECT FROM managers),'owner',EXISTS(SELECT FROM owners),
        'term',(SELECT jsonb_build_object('revision',revision,'starts',starts_on,'ends',ends_on,'available',available,'enabled',enabled,'reference',reference)
            FROM rumo.current_channel_entitlements WHERE organization_id=$2),
        'channel',CASE WHEN EXISTS(SELECT FROM owners) THEN (SELECT jsonb_build_object('revision',revision,'label',label,'url',url,'enabled',enabled,
            'service',service,'entitlement',entitlement_revision) FROM rumo.external_channels WHERE organization_id=$2 ORDER BY revision DESC LIMIT 1) END)
        WHERE EXISTS(SELECT FROM managers) OR EXISTS(SELECT FROM owners)`, actorID(r), org).Scan(&view)
	writeOne(w, 200, view, err)
}
func (api demoAPI) channelTerms(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var in struct {
		Revision                int
		Enabled                 bool
		Starts, Ends, Reference string
	}
	if !readJSON(w, r, &in) {
		return
	}
	starts, e1 := time.Parse(time.DateOnly, in.Starts)
	ends, e2 := time.Parse(time.DateOnly, in.Ends)
	if e1 != nil || e2 != nil || ends.Before(starts) || in.Revision < 0 || !validReviewText(in.Reference, 200) {
		http.Error(w, "Confira a vigência e a referência contratual do canal.", 400)
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var lock pgtype.UUID
		if err := tx.QueryRow(ctx, accessSQL+` SELECT o.id FROM rumo.organizations o WHERE o.id IN (`+channelCommercialScope+`) FOR UPDATE OF o`, actorID(r), org).Scan(&lock); err != nil {
			return err
		}
		var rev int
		var assignment pgtype.UUID
		err := tx.QueryRow(ctx, accessSQL+` SELECT COALESCE((SELECT max(revision) FROM rumo.channel_entitlements WHERE organization_id=$2),0),
            (SELECT a.id FROM rumo.portfolio_assignments a WHERE a.client_id=$2 AND a.partner_id IN (`+partnerManagers+`) AND a.revoked_at IS NULL ORDER BY a.id LIMIT 1)
            WHERE EXISTS(`+channelCommercialScope+`)`, actorID(r), org).Scan(&rev, &assignment)
		if err != nil {
			return err
		}
		if rev != in.Revision {
			return cycleError("A contratação do canal mudou. Confira a revisão atual.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.channel_entitlements(organization_id,revision,assignment_id,enabled,starts_on,ends_on,reference,actor_id)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, org, rev+1, assignment, in.Enabled, starts, ends, in.Reference, actorID(r))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details) VALUES
            ($1,$2,'external_channel.entitlement','organization',$1,jsonb_build_object('revision',$3::int,'current',$4::bool))`, org, actorID(r), rev+1, in.Enabled)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}

type externalChannel struct {
	Label   string `json:"label"`
	URL     string `json:"url"`
	Service string `json:"service"`
}

func validChannelURL(raw string) bool {
	if len(raw) > 2000 || strings.ContainsAny(raw, "\r\n\t\\ ") {
		return false
	}
	u, err := url.ParseRequestURI(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Opaque == "" && u.Fragment == ""
}
func (api demoAPI) saveChannel(w http.ResponseWriter, r *http.Request) {
	org, ok := routeID(w, r)
	if !ok {
		return
	}
	var in struct {
		externalChannel
		Revision, Entitlement int
		Enabled               bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Revision < 0 || in.Entitlement < 1 || !validReviewText(in.Label, 150) || !validChannelURL(in.URL) || in.Service != "company" && in.Service != "provider" {
		http.Error(w, "Informe o nome, o responsável pelo canal e um endereço HTTPS válido.", 400)
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var lock pgtype.UUID
		if err := tx.QueryRow(ctx, accessSQL+` SELECT o.id FROM rumo.organizations o WHERE o.id IN (`+clientScope+`) FOR UPDATE OF o`, actorID(r), org).Scan(&lock); err != nil {
			return err
		}
		var rev int
		err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT max(revision) FROM rumo.external_channels WHERE organization_id=$1),0)
            FROM rumo.current_channel_entitlements WHERE organization_id=$1 AND revision=$2 AND available`, org, in.Entitlement).Scan(&rev)
		if err != nil {
			return err
		}
		if rev != in.Revision {
			return cycleError("O canal externo mudou. Confira a revisão atual.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.external_channels(organization_id,revision,entitlement_revision,label,url,service,enabled,actor_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			org, rev+1, in.Entitlement, in.Label, in.URL, in.Service, in.Enabled, actorID(r))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rumo.audit_events(organization_id,actor_id,action,resource_type,resource_id,details) VALUES
            ($1,$2,'external_channel.configured','organization',$1,jsonb_build_object('revision',$3::int,'current',$4::bool))`, org, actorID(r), rev+1, in.Enabled)
		return err
	})
	if err != nil {
		cycleFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
