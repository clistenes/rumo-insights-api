package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const journeyTeamScope = `SELECT o.id FROM rumo.organizations o JOIN grants g ON g.organization_id=o.id
    WHERE o.id=$2 AND o.kind='client' AND o.archived_at IS NULL AND g.role_code='journey_member'`

const individualJourneySQL = accessSQL + `
    SELECT jsonb_build_object('id',c.id,'name',c.name,'started',j.started_at,'edition',frozen.revision,'canAdoptEdition',($4 AND c.status<>'closed' AND rumo.contract_access(c.organization_id) IN ('active','warning')),'activeEdition',` + activeEdition + `,'updates',` + journeyEditionUpdates + `,'version',j.version,'showFarol',rumo.show_farol(c.organization_id),
        'coordinator',j.coordinator,'coordinationRevision',j.coordination_revision,'structureRevision',j.structure_revision,'stages',COALESCE((SELECT jsonb_agg(stage-'activities' ORDER BY n)
            FROM jsonb_array_elements(COALESCE(j.custom_stages,j.stages)) WITH ORDINALITY stages(stage,n)),'[]'),
        'accessRevision',j.access_revision,'canWrite',rumo.contract_access(c.organization_id) IN ('active','warning'),'next',s.next,'done',s.done,'total',s.total,'activities',COALESCE((SELECT jsonb_agg(jsonb_build_object(
            'editable',($4 OR rumo.journey_member_can_edit(c.id,$1,a->>'id')),'stage',stage->>'name','complementary',COALESCE((a->>'complementary')::boolean,false),'id',a->>'id','name',a->>'name','guide',a->>'guide','area',a->>'area','evidence',a->>'evidence','status',COALESCE(u.status,'pending'),
            'responsible',u.responsible,'due',u.due_date,'revision',COALESCE(u.revision,0),'started',u.started_on,'finished',u.finished_on,'note',u.note,
            'history',(SELECT COALESCE(jsonb_agg(jsonb_build_object('revision',h.revision,'status',h.status,'note',h.note,'responsible',h.responsible,'due',h.due_date,
                'started',h.started_on,'finished',h.finished_on,'author',p.name,'at',h.saved_at) ORDER BY h.revision DESC),'[]') FROM rumo.journey_updates h
                JOIN rumo.accounts actor ON actor.id=h.author_id JOIN rumo.people p ON p.id=actor.person_id WHERE h.cycle_id=c.id AND h.activity=a->>'id')) ORDER BY n,k) FROM jsonb_array_elements(COALESCE(j.custom_stages,j.stages)) WITH ORDINALITY stages(stage,n)
            CROSS JOIN LATERAL jsonb_array_elements(stage->'activities') WITH ORDINALITY items(a,k)
            LEFT JOIN LATERAL (SELECT revision,status,responsible,due_date,started_on,finished_on,note FROM rumo.journey_updates WHERE cycle_id=c.id AND activity=a->>'id' ORDER BY revision DESC LIMIT 1) u ON true),'[]'),
        'summary',(SELECT jsonb_build_object('id',p.id,'at',p.generated_at,'projection',p.projection) FROM rumo.program_summaries p
            WHERE $4 AND p.cycle_id=c.id ORDER BY p.generated_at DESC,p.id DESC LIMIT 1))
    FROM rumo.cycles c JOIN rumo.active_journey_editions frozen ON frozen.edition_id=c.journey_edition LEFT JOIN rumo.journeys j ON j.cycle_id=c.id LEFT JOIN rumo.journey_summaries s ON s.cycle_id=c.id
    WHERE c.organization_id=$2 AND c.id=$3 AND c.mode='official' AND (($4 AND EXISTS(` + clientScope + `)) OR (NOT $4 AND j.cycle_id IS NOT NULL AND EXISTS(` + journeyTeamScope + `)))`

// Keep the session locked until the operation finishes. Serialize cycle changes before checking the current grants.
func (a individualLogin) workspace(page string) http.HandlerFunc {
	return a.scopedWorkspace(page, false)
}

func (a individualLogin) scopedWorkspace(page string, team bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || !validLoginToken(cookie.Value) {
			authFailure(w)
			return
		}
		var org, cycle, summary, fileID pgtype.UUID
		if org.Scan(chi.URLParam(r, "id")) != nil || page != "cycles" && cycle.Scan(chi.URLParam(r, "cycleID")) != nil ||
			page == "file" && fileID.Scan(chi.URLParam(r, "fileID")) != nil || (page == "summary" || page == "summaryView") && summary.Scan(chi.URLParam(r, "summaryID")) != nil {
			http.Error(w, "Identificador inválido.", 400)
			return
		}
		ctx := r.Context()
		var data json.RawMessage
		var original []byte
		var filename string
		var authenticated bool
		writing := r.Method == http.MethodPost
		var preference struct{ Receive *bool }
		if page == "preference" {
			if !readLimitedJSON(w, r, &preference, 1024) {
				return
			}
			if preference.Receive == nil {
				http.Error(w, "Informe a preferência.", 400)
				return
			}
		}
		var coordinator programCoordinator
		var generation struct{ ID pgtype.UUID }
		if page == "coordinator" {
			var ok bool
			coordinator, ok = readProgramCoordinator(w, r)
			if !ok {
				return
			}
		}
		if page == "generate" {
			if !readLimitedJSON(w, r, &generation, 2048) {
				return
			}
			if !generation.ID.Valid {
				http.Error(w, "Identificador da geração inválido.", 400)
				return
			}
		}
		var structure journeyStructureChange
		if page == "structure" {
			var ok bool
			structure, ok = readJourneyStructure(w, r)
			if !ok {
				return
			}
		}
		var activity string
		var attachment journeyAttachment
		if page == "evidence" && writing {
			var ok bool
			attachment, ok = readJourneyAttachment(w, r)
			if !ok {
				return
			}
			activity = attachment.Activity
		}
		var preliminary preliminaryInput
		if page == "preliminary" && writing {
			var ok bool
			preliminary, ok = readPreliminary(w, r)
			if !ok {
				return
			}
		}
		var permission journeyAccessChange
		if page == "permissions" && writing {
			var ok bool
			permission, ok = readJourneyAccess(w, r)
			if !ok {
				return
			}
		}
		var change journeyChange
		if page == "activity" {
			var ok bool
			change, ok = readJourneyChange(w, r)
			activity = change.Activity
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
			ac := assessmentAccess{org: org, cycle: cycle, actor: profile.Account, client: !team}
			if err := authorizeWorkspace(ctx, tx, ac, page, team, writing && page != "visit" && page != "preference", activity); err != nil {
				return err
			}
			switch page {
			case "evidence":
				if writing {
					return saveJourneyAttachment(ctx, tx, ac, attachment)
				}
				return listJourneyFiles(ctx, tx, ac, &data)
			case "file":
				return readJourneyFile(ctx, tx, ac, fileID, &filename, &original)
			case "permissions":
				if writing {
					return saveJourneyAccess(ctx, tx, ac, permission)
				}
				return tx.QueryRow(ctx, accessSQL+`, candidates AS (`+journeyMemberCandidates+`)
                    SELECT jsonb_build_object('revision',j.access_revision,'mode',j.edit_mode,'members',COALESCE((SELECT jsonb_agg(to_jsonb(m) ORDER BY m.name,m.id) FROM candidates m),'[]'),
                    'assignments',COALESCE((SELECT jsonb_agg(jsonb_build_object('activity',d.activity,'account',d.account_id) ORDER BY d.activity,d.account_id)
                        FROM rumo.journey_assignments d WHERE d.cycle_id=j.cycle_id),'[]')) FROM rumo.journeys j WHERE j.cycle_id=$3 AND j.organization_id IN (`+clientScope+`)`,
					profile.Account, org, cycle).Scan(&data)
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
			case "visit":
				data, err = readIndividualVisit(ctx, tx, ac, tokenHash(cookie.Value))
				return err
			case "preference":
				return saveJourneyPreference(ctx, tx, ac, *preference.Receive)
			case "coordinator":
				return saveProgramCoordinator(ctx, tx, ac, coordinator)
			case "generate":
				var doc programSummary
				if err = storeProgramSummary(ctx, tx, ac, generation.ID, &doc); err != nil {
					return err
				}
				data, err = json.Marshal(doc)
				return err
			case "summaries":
				return tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('id',s.id,'at',s.generated_at,'author',p.name)
                    ORDER BY s.generated_at DESC,s.id DESC),'[]') FROM rumo.program_summaries s JOIN rumo.accounts a ON a.id=s.generated_by
                    JOIN rumo.people p ON p.id=a.person_id WHERE s.organization_id=$1 AND s.cycle_id=$2`, org, cycle).Scan(&data)
			case "summaryView":
				return tx.QueryRow(ctx, `SELECT projection FROM rumo.program_summaries WHERE organization_id=$1 AND cycle_id=$2 AND id=$3`, org, cycle, summary).Scan(&data)
			case "structure":
				return saveJourneyStructure(ctx, tx, ac, structure)
			case "start":
				return startJourney(ctx, tx, ac)
			case "activity":
				return saveJourneyChange(ctx, tx, ac, change)
			case "cycles":
				if team {
					return tx.QueryRow(ctx, accessSQL+` SELECT COALESCE(jsonb_agg(jsonb_build_object('id',c.id,'name',c.name) ORDER BY c.created_at DESC,c.id),'[]')
                        FROM rumo.cycles c JOIN rumo.journeys j ON j.cycle_id=c.id WHERE c.mode='official' AND c.organization_id IN (`+journeyTeamScope+`)`, profile.Account, org).Scan(&data)
				}
				return tx.QueryRow(ctx, dashboardListSQL, profile.Account, org).Scan(&data)
			case "overview":
				return tx.QueryRow(ctx, dashboardCycleSQL, profile.Account, org, cycle).Scan(&data)
			case "journey":
				return tx.QueryRow(ctx, individualJourneySQL, profile.Account, org, cycle, !team).Scan(&data)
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
		if writing && page != "visit" && page != "generate" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if page == "file" {
			downloadPrivate(w, filename, original)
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

func authorizeWorkspace(ctx context.Context, tx pgx.Tx, ac assessmentAccess, page string, team, writing bool, activity string) error {
	scope := clientScope
	if team {
		scope = journeyTeamScope
	}
	if writing {
		var locked pgtype.UUID
		err := tx.QueryRow(ctx, accessSQL+` SELECT id FROM rumo.cycles WHERE id=$3 AND organization_id IN (`+scope+`) AND mode='official' FOR UPDATE`, ac.actor, ac.org, ac.cycle).Scan(&locked)
		if err != nil {
			return err
		}
	}
	module := "v7journey"
	if page == "documents" {
		module = "fiscal"
	} else if page == "preliminary" {
		module = "inventario"
	}
	var allowed bool
	err := tx.QueryRow(ctx, accessSQL+` SELECT EXISTS(`+scope+`) AND rumo.contract_access($2) IN ('active','warning','read_only','export')
                AND (NOT $4 OR rumo.contract_access($2) IN ('active','warning')) AND ($7 OR EXISTS(SELECT FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code='v8dashboard' AND available))
                AND ($6::uuid IS NULL OR EXISTS(SELECT FROM rumo.cycles c WHERE c.id=$6 AND c.organization_id=$2 AND c.mode='official'))
                AND (NOT $7 OR $6::uuid IS NULL OR EXISTS(SELECT FROM rumo.journeys j WHERE j.cycle_id=$6 AND j.organization_id=$2))
                AND (NOT ($7 AND $4) OR rumo.journey_member_can_edit($6,$1,$8))
                AND ($3 OR EXISTS(SELECT FROM rumo.company_menu($2,`+publishedMenu+`) WHERE code=$5 AND available))`,
		ac.actor, ac.org, !team && (page == "cycles" || page == "overview"), writing, module, ac.cycle, team, activity).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return pgx.ErrNoRows
	}
	return nil
}
