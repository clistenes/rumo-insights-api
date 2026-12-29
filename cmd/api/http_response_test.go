package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCanceledRequestIsNotADatabaseFailure(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{context.Canceled, 499},
		{fmt.Errorf("consulta: %w", context.Canceled), 499},
		{context.DeadlineExceeded, http.StatusInternalServerError},
		{errors.New("falha interna"), http.StatusInternalServerError},
	} {
		w := httptest.NewRecorder()
		writeOne(w, http.StatusOK, nil, tc.err)
		if w.Code != tc.want || strings.Contains(w.Body.String(), tc.err.Error()) {
			t.Errorf("writeOne(%v) = %d %q, want %d without internal details", tc.err, w.Code, w.Body.String(), tc.want)
		}
	}
}
