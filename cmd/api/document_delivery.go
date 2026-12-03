package main

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (a individualLogin) sendPendingDocumentInvitation(ctx context.Context) (bool, error) {
	var processed bool
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		var id pgtype.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM rumo.document_invitations WHERE issuer=$1 AND mail_state='queued'
    AND retry_at<=clock_timestamp() ORDER BY retry_at,id LIMIT 1`, a.config.Issuer).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// Keep the same cycle/invitation lock order as selection changes and revocations.
		inv, err := activeInvite(ctx, tx, id, a.config.Issuer)
		if errors.Is(err, pgx.ErrNoRows) {
			_, err = tx.Exec(ctx, `UPDATE rumo.document_invitations SET mail_state='cancelled' WHERE id=$1 AND mail_state='queued'`, id)
			processed = true
			return err
		}
		if err != nil {
			return err
		}
		var queued bool
		if err = tx.QueryRow(ctx, `SELECT mail_state='queued' AND retry_at<=clock_timestamp() FROM rumo.document_invitations WHERE id=$1`, id).Scan(&queued); err != nil || !queued {
			return err
		}
		var visible bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1`+selectionJoin+individualDocumentVisible+`)`, inv.Cycle, inv.Revision).Scan(&visible); err != nil {
			return err
		}
		state := "cancelled"
		if visible {
			link := a.config.Frontend + "/documentos/#convite=" + id.String()
			state = "delivered"
			if err = a.config.Mail.send(ctx, inv.Email, "Convite para documentos", "Você recebeu um convite individual para consultar documentos do ciclo. Abra este endereço e solicite o código de acesso.\r\n"+link, id.String()); err != nil {
				state = "queued"
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE rumo.document_invitations SET mail_state=$2,delivery_attempts=delivery_attempts+1,
    retry_at=clock_timestamp()+interval '1 minute'*least(60,delivery_attempts+1) WHERE id=$1`, id, state); err != nil {
			return err
		}
		processed = true
		return inv.event(ctx, tx, "invite_mail_"+state, "")
	})
	return processed, err
}
