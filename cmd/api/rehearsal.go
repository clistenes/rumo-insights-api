package main

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type rehearsalResult struct {
	Label   string         `json:"label"`
	Company string         `json:"company"`
	Cycle   string         `json:"cycle"`
	Test    string         `json:"test"`
	Period  string         `json:"period"`
	Export  bool           `json:"export"`
	View    assessmentView `json:"view"`
}

func (a individualLogin) rehearsal(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || !validLoginToken(cookie.Value) {
		authFailure(w)
		return
	}
	var ac assessmentAccess
	var parent pgtype.UUID
	kind, format := chi.URLParam(r, "kind"), chi.URLParam(r, "format")
	if ac.org.Scan(chi.URLParam(r, "id")) != nil || parent.Scan(chi.URLParam(r, "cycleID")) != nil || ac.cycle.Scan(chi.URLParam(r, "testID")) != nil ||
		kind != "" && ((kind != "executivo" && kind != "tecnico") || (format != "pdf" && format != "docx")) {
		http.NotFound(w, r)
		return
	}
	closeTest := r.Method == http.MethodPost
	if closeTest {
		var in struct{ Confirmed bool }
		if !readLimitedJSON(w, r, &in, 1024) {
			return
		}
		if !in.Confirmed {
			http.Error(w, "Confirme o encerramento do teste.", 400)
			return
		}
	}
	ctx := r.Context()
	var result rehearsalResult
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		p, err := individualSession(ctx, tx, cookie.Value, a.config.Issuer)
		if errors.Is(err, pgx.ErrNoRows) {
			return errIndividualSession
		}
		if err != nil {
			return err
		}
		ac.actor = p.Account
		if err = authorizeCyclePreparation(ctx, tx, ac.actor, ac.org); err != nil {
			return err
		}
		return readRehearsal(ctx, tx, ac, parent, a.config.Issuer, closeTest, kind != "", &result)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	if closeTest {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if kind == "" {
		writeOne(w, 200, result, nil)
		return
	}
	files, err := rehearsalDocuments(result, kind)
	if err != nil {
		apiError(w, err)
		return
	}
	for _, f := range files {
		if f.Key == format {
			w.Header().Set("Content-Type", f.Media)
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
			_, _ = w.Write(f.Bytes)
			return
		}
	}
	http.NotFound(w, r)
}

// Lock the preparation first, as in restart and scheduled opening. A stale
// browser tab must never close a replacement rehearsal or the official cycle.
func readRehearsal(ctx context.Context, tx pgx.Tx, ac assessmentAccess, parent pgtype.UUID, issuer string, closeTest, export bool, out *rehearsalResult) error {
	var instrument pgtype.UUID
	var digest string
	var inventory, plan, report bool
	err := tx.QueryRow(ctx, `WITH menu AS (SELECT code FROM rumo.company_menu($1,`+publishedMenu+`) WHERE available)
        SELECT c.instrument_version_id,e.package_digest,EXISTS(SELECT FROM menu WHERE code='inventario'),
            EXISTS(SELECT FROM menu WHERE code='plano'),EXISTS(SELECT FROM menu WHERE code='relatorio')
        FROM rumo.cycles c JOIN rumo.native_method_editions e ON e.published_version=c.instrument_version_id
        WHERE c.organization_id=$1 AND c.id=$2 AND e.issuer=$3 AND c.mode='official' AND c.status IN ('draft','scheduled')
        AND EXISTS(SELECT FROM menu WHERE code='resultados') FOR UPDATE OF c`, ac.org, parent, issuer).Scan(&instrument, &digest, &inventory, &plan, &report)
	if err != nil {
		return err
	}
	if export && !report {
		return pgx.ErrNoRows
	}

	var status string
	var snapshot frozenAssessment
	err = tx.QueryRow(ctx, `SELECT t.status,t.scope_snapshot FROM rumo.cycles t
        WHERE t.organization_id=$1 AND t.id=$2 AND t.test_for_cycle_id=$3 AND t.mode='test' AND t.instrument_version_id=$4
        AND t.scope_snapshot->'instrument'->>'packageDigest'=$5 AND t.scope_snapshot->>'method'=$6 FOR UPDATE OF t`,
		ac.org, ac.cycle, parent, instrument, digest, nativeMethodVersion).Scan(&status, &snapshot)
	if err != nil {
		return err
	}
	if status == "open" && closeTest {
		pkg, err := currentNativePackage()
		if err != nil {
			return err
		}
		if digest != pkg.Digest {
			return cycleError("O teste requer a versão do método usada na abertura.")
		}
		if err = closeRehearsal(ctx, tx, ac, snapshot); err != nil {
			return err
		}
	} else if status != "closed" {
		return pgx.ErrNoRows
	}

	var calc assessment
	var due string
	var counts participation
	err = tx.QueryRow(ctx, `SELECT a.result,o.name,t.name,t.eligible_count,
        (SELECT count(*) FROM rumo_survey.submissions s WHERE s.cycle_id=t.id AND s.organization_id=t.organization_id),
        to_char(t.opened_at AT TIME ZONE 'America/Fortaleza','DD/MM/YYYY HH24:MI')||' a '||to_char(t.closed_at AT TIME ZONE 'America/Fortaleza','DD/MM/YYYY HH24:MI'),
        to_char((t.closed_at+interval '30 days') AT TIME ZONE 'America/Fortaleza','YYYY-MM-DD')
        FROM rumo.rehearsal_assessments a JOIN rumo.cycles t ON t.id=a.cycle_id AND t.organization_id=a.organization_id
        JOIN rumo.organizations o ON o.id=t.organization_id WHERE a.organization_id=$1 AND a.cycle_id=$2`, ac.org, ac.cycle).
		Scan(&calc, &out.Company, &out.Cycle, &counts.Eligible, &counts.Completed, &out.Period, &due)
	if err != nil {
		return err
	}
	out.Test = ac.cycle.String()
	out.Label = "TESTE"
	out.Export = report
	view := &out.View
	view.Version = snapshot.Method
	view.Notice = calc.Notice
	if len(calc.Scopes) == 0 {
		return nil
	}
	counts.Valid = calc.Scopes[0].Base
	counts.Excluded = counts.Completed - counts.Valid
	view.Participation = &counts
	view.Scopes = calc.Scopes
	if inventory {
		view.MatrixLegend = matrixLegend(snapshot.MatrixSize)
	} else {
		for i := range view.Scopes {
			view.Scopes[i].Risks = nil
		}
	}
	if plan {
		for _, item := range calc.Referrals {
			view.Actions = append(view.Actions, actionView{Type: item.Type, Scope: item.Scope, Sector: item.Sector, Priority: 1, Due: due})
		}
	}
	return nil
}

func closeRehearsal(ctx context.Context, tx pgx.Tx, ac assessmentAccess, snapshot frozenAssessment) error {
	calc, err := scoreSubmissions(ctx, tx, ac.org, ac.cycle, snapshot)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE rumo.cycles SET status='closed',closed_at=clock_timestamp() WHERE id=$1 AND mode='test'`, ac.cycle)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE rumo_survey.invites SET revoked_at=clock_timestamp() WHERE cycle_id=$1 AND revoked_at IS NULL`, ac.cycle)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rumo.rehearsal_assessments(organization_id,cycle_id,result) VALUES($1,$2,$3)`, ac.org, ac.cycle, calc)
	if err != nil {
		return err
	}
	return recordAssessmentEvent(ctx, tx, ac, "test-assessed", map[string]string{"method": snapshot.Method})
}

// Never call signReport, saveDocument or the official Plan for a rehearsal.
func rehearsalDocuments(out rehearsalResult, kind string) ([]documentFormat, error) {
	title := "Resumo executivo"
	if kind == "tecnico" {
		title = "Relatório técnico"
	}
	doc := reportContent{Title: "TESTE · " + title, Organization: out.Company, Cycle: out.Cycle, Collection: out.Period, Method: out.View.Version}
	general := []string{out.View.Notice}
	if p := out.View.Participation; p != nil {
		general = append(general, fmt.Sprintf("%d elegíveis · %d concluídos · %d excluídos da pontuação · %d válidos", p.Eligible, p.Completed, p.Excluded, p.Valid))
	} else if out.View.Notice == "" {
		general = append(general, "Base quantitativa protegida por confidencialidade.")
	}
	doc.add("Resultado geral", general)
	for _, scope := range out.View.Scopes {
		var indicators, risks []string
		for _, i := range scope.Indicators {
			if kind == "executivo" && i.Domain == "" && i.Direction != "exposicao" {
				continue
			}
			line := fmt.Sprintf("%s · %s · base %d · %g%% desfavorável", i.Name, i.Class, i.Base, i.UnfavorablePercent)
			if i.Mean != nil {
				line += fmt.Sprintf(" · escore %g", *i.Mean)
			}
			indicators = append(indicators, line)
		}
		for _, r := range scope.Risks {
			line := fmt.Sprintf("%s · %s · P %d × S %d · %g%%", r.Name, r.Level, r.Probability, r.Severity, r.Prevalence)
			if r.UnderReview {
				line += " · sob apuração"
			}
			risks = append(risks, line)
		}
		doc.add("TESTE · "+scope.Name+" · Resultados do questionário", indicators)
		doc.add("TESTE · "+scope.Name+" · Matriz e inventário", risks)
		doc.add("TESTE · Relatos", originLines(scope))
	}
	var actions []string
	for _, a := range out.View.Actions {
		actions = append(actions, fmt.Sprintf("%s · %s · prioridade 1 · 30 dias · até %s", a.Scope, a.Type, a.Due))
	}
	doc.add("TESTE · Plano de ação simulado", actions)
	return renderNarrativeDocuments(doc, "TESTE-"+kind+"-"+out.Test, "TESTE · Sem validade oficial", []string{"Ensaio " + out.Test + " · Sem assinatura e sem efeito no ciclo oficial."}, nil)
}
