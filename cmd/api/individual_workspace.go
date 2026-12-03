package main

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const individualJourneySQL = accessSQL + `
    SELECT jsonb_build_object('id',c.id,'name',c.name,'started',j.started_at,'version',j.version,'showFarol',rumo.show_farol(c.organization_id),
        'canWrite',rumo.contract_access(c.organization_id) IN ('active','warning'),'next',s.next,'done',s.done,'total',s.total,'activities',COALESCE((SELECT jsonb_agg(jsonb_build_object(
            'stage',stage->>'name','id',a->>'id','name',a->>'name','guide',a->>'guide','evidence',a->>'evidence','status',COALESCE(u.status,'pending'),
            'responsible',u.responsible,'due',u.due_date,'revision',COALESCE(u.revision,0),'started',u.started_on,'finished',u.finished_on,'note',u.note,
            'history',(SELECT COALESCE(jsonb_agg(jsonb_build_object('revision',h.revision,'status',h.status,'note',h.note,'responsible',h.responsible,'due',h.due_date,
                'started',h.started_on,'finished',h.finished_on,'author',p.name,'at',h.saved_at) ORDER BY h.revision DESC),'[]') FROM rumo.journey_updates h
                JOIN rumo.accounts actor ON actor.id=h.author_id JOIN rumo.people p ON p.id=actor.person_id WHERE h.cycle_id=c.id AND h.activity=a->>'id')) ORDER BY n,k) FROM jsonb_array_elements(COALESCE(j.custom_stages,j.stages)) WITH ORDINALITY stages(stage,n)
            CROSS JOIN LATERAL jsonb_array_elements(stage->'activities') WITH ORDINALITY items(a,k)
            LEFT JOIN LATERAL (SELECT revision,status,responsible,due_date,started_on,finished_on,note FROM rumo.journey_updates WHERE cycle_id=c.id AND activity=a->>'id' ORDER BY revision DESC LIMIT 1) u ON true),'[]'),
        'summary',(SELECT jsonb_build_object('id',p.id,'at',p.generated_at,'projection',p.projection) FROM rumo.program_summaries p
            WHERE p.cycle_id=c.id ORDER BY p.generated_at DESC,p.id DESC LIMIT 1))
    FROM rumo.cycles c LEFT JOIN rumo.journeys j ON j.cycle_id=c.id LEFT JOIN rumo.journey_summaries s ON s.cycle_id=c.id
    WHERE c.organization_id=$2 AND c.id=$3 AND c.mode='official' AND EXISTS(` + clientScope + `)`

// Keep the session locked until the operation finishes. Serialize cycle changes before checking the current grants.
func (a individualLogin) workspace(page string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || !validLoginToken(cookie.Value) {
			authFailure(w)
			return
		}
		var org, cycle, summary pgtype.UUID
		if org.Scan(chi.URLParam(r, "id")) != nil || page != "cycles" && cycle.Scan(chi.URLParam(r, "cycleID")) != nil ||
			page == "summary" && summary.Scan(chi.URLParam(r, "summaryID")) != nil {
			http.Error(w, "Identificador inválido.", 400)
			return
		}
		ctx := r.Context()
		var data json.RawMessage
		var original []byte
		var authenticated bool
		writing := r.Method == http.MethodPost
		var preliminary preliminaryInput
		if page == "preliminary" && writing {
			var ok bool
			preliminary, ok = readPreliminary(w, r)
			if !ok {
				return
			}
		}
		var change journeyChange
		if page == "activity" {
			var ok bool
			change, ok = readJourneyChange(w, r)
			if !ok {
				return
			}
		}
		err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
			profile, err := individualSession(ctx, tx, cookie.Value, a.config.Issuer)
			if err != nil {
				return err
			}
			authenticated = true
			if writing {
				var locked pgtype.UUID
				err = tx.QueryRow(ctx, accessSQL+` SELECT id FROM rumo.cycles WHERE id=$3 AND organization_id IN (`+clientScope+`) AND mode='official' FOR UPDATE`, profile.Account, org, cycle).Scan(&locked)
				if err != nil {
					return err
				}
			}
			module := "v7journey"
			if page == "preliminary" {
				module = "inventario"
			}
			var allowed bool
			err = tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(`+clientScope+`) AND rumo.contract_access($2) IN ('active','warning','read_only','export')
                AND (NOT $4 OR rumo.contract_access($2) IN ('active','warning')) AND EXISTS(SELECT FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code='v8dashboard' AND available)
                AND ($6::uuid IS NULL OR EXISTS(SELECT FROM rumo.cycles c WHERE c.id=$6 AND c.organization_id=$2 AND c.mode='official'))
                AND ($3 OR EXISTS(SELECT FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code=$5 AND available))`,
				profile.Account, org, page == "cycles" || page == "overview", writing, module, cycle).Scan(&allowed)
			if err != nil {
				return err
			}
			if !allowed {
				return pgx.ErrNoRows
			}
			ac := assessmentAccess{org: org, cycle: cycle, actor: profile.Account, client: true}
			switch page {
			case "preliminary":
				if writing {
					return savePreliminary(ctx, tx, ac, preliminary)
				}
				rows, err := loadPreliminary(ctx, tx, cycle)
				if err != nil {
					return err
				}
				data, err = json.Marshal(rows)
				return err
			case "start":
				return startJourney(ctx, tx, ac)
			case "activity":
				return saveJourneyChange(ctx, tx, ac, change)
			case "cycles":
				return tx.QueryRow(ctx, dashboardListSQL, profile.Account, org).Scan(&data)
			case "overview":
				return tx.QueryRow(ctx, dashboardCycleSQL, profile.Account, org, cycle).Scan(&data)
			case "journey":
				return tx.QueryRow(ctx, individualJourneySQL, profile.Account, org, cycle).Scan(&data)
			case "summary":
				return tx.QueryRow(ctx, `SELECT p.pdf FROM rumo.program_summaries p JOIN rumo.cycles c ON c.id=p.cycle_id AND c.organization_id=p.organization_id
                WHERE p.organization_id=$1 AND p.cycle_id=$2 AND p.id=$3 AND c.mode='official'`, org, cycle, summary).Scan(&original)
			}
			return pgx.ErrNoRows
		})
		if errors.Is(err, pgx.ErrNoRows) {
			if !authenticated {
				authFailure(w)
			} else {
				http.Error(w, "Recurso indisponível.", 404)
			}
			return
		}
		var conflict cycleError
		if errors.As(err, &conflict) {
			http.Error(w, conflict.Error(), http.StatusConflict)
			return
		}
		if err != nil {
			loginUnavailable(w)
			return
		}
		if writing {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if page == "summary" {
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", `attachment; filename="resumo-do-programa.pdf"`)
			_, _ = w.Write(original)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}
}
