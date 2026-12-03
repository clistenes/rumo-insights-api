//go:build rumo_demo

package main

import (
	"net/http"
	"os"
	"strconv"

	"github.com/jackc/pgx/v5"
)

func (api demoAPI) changeSelection(w http.ResponseWriter, r *http.Request) {
	in, ok := readSelectionChange(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return saveSelection(ctx, tx, ac, in, documentVisible)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api demoAPI) selection(w http.ResponseWriter, r *http.Request) {
	var view selectionView
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		var err error
		view.Revision, err = selectionRevision(ctx, tx, ac.cycle)
		if err != nil {
			return err
		}
		view.Documents, err = selectedVersions(ctx, tx, ac.cycle, view.Revision)
		return err
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	writeOne(w, 200, view, nil)
}

func (api demoAPI) selectionArchive(w http.ResponseWriter, r *http.Request) {
	expected, err := strconv.Atoi(r.URL.Query().Get("revision"))
	if err != nil || expected < 1 {
		http.Error(w, "Informe a revisão da seleção.", 400)
		return
	}
	var file *os.File
	defer func() {
		if file != nil {
			file.Close()
			os.Remove(file.Name())
		}
	}()
	ctx := r.Context()
	err = api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		revision, err := selectionRevision(ctx, tx, ac.cycle)
		if err != nil {
			return err
		}
		if revision != expected {
			return cycleError("Confira a seleção atual antes de exportar.")
		}
		file, err = os.CreateTemp("", "rumo-selecao-*.zip")
		if err != nil {
			return err
		}
		if err = writeSelectionArchive(ctx, tx, ac, revision, file, documentVisible); err != nil {
			return err
		}
		return recordAssessmentEvent(ctx, tx, ac, "document.selection_exported", map[string]int{"revision": revision})
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	sendSelectionArchive(w, file, expected)
}
