//go:build rumo_demo

package main

import (
	"github.com/jackc/pgx/v5"
	"net/http"
)

// Resolve the execution and its immutable revision from the issued plan.
// A later change of proof or ownership must not replace the selected original.
func (api demoAPI) evidenceDocument(w http.ResponseWriter, r *http.Request) {
	in, ok := readEvidenceSource(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := api.withWorkingCycle(w, r, workAdmin, "", func(tx pgx.Tx, ac assessmentAccess) error {
		return storeExecutionEvidence(ctx, tx, ac, in)
	})
	if err != nil {
		assessmentFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
