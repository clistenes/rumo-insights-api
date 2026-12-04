package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/smtp"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type enrollmentMailer struct {
	address, from, user, password, mode string
	roots                               *x509.CertPool
}

func enrollmentMailEnvironment() (*enrollmentMailer, error) {
	address, from := os.Getenv("RUMO_SMTP_ADDRESS"), os.Getenv("RUMO_SMTP_FROM")
	user, path, mode := os.Getenv("RUMO_SMTP_USER"), os.Getenv("RUMO_SMTP_PASSWORD_FILE"), os.Getenv("RUMO_SMTP_TLS")
	if address == "" && from == "" && user == "" && path == "" && mode == "" {
		return nil, nil
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || port == "" || !inviteAddress(from) || (user == "") != (path == "") {
		return nil, errors.New("invalid SMTP address, sender or credentials")
	}
	if mode == "" {
		mode = "starttls"
	}
	if mode != "starttls" && mode != "implicit" {
		return nil, errors.New("SMTP requires starttls or implicit TLS")
	}
	m := &enrollmentMailer{address: address, from: from, user: user, mode: mode}
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, errors.New("cannot read SMTP password file")
		}
		m.password = strings.TrimRight(string(data), "\r\n")
		if m.password == "" {
			return nil, errors.New("empty SMTP password")
		}
	}
	return m, nil
}

func (m *enrollmentMailer) deliver(ctx context.Context, to, company, link string, id pgtype.UUID) error {
	body := fmt.Sprintf("A administração de %s convidou você para acessar a plataforma. Abra o convite e entre no provedor com o e-mail que recebeu esta mensagem.\r\n\r\n%s", company, link)
	return m.send(ctx, to, "Convite de acesso individual", body, id.String())
}

func (m *enrollmentMailer) send(ctx context.Context, to, subject, body, messageID string) error {
	return m.sendMessage(ctx, to, subject, messageID, func(w io.Writer) error {
		_, err := fmt.Fprintf(w, "Content-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n", body)
		return err
	})
}

func (m *enrollmentMailer) sendMessage(ctx context.Context, to, subject, messageID string, writeBody func(io.Writer) error) error {
	if !inviteAddress(to) {
		return errors.New("invalid recipient")
	}
	host, _, err := net.SplitHostPort(m.address)
	if err != nil {
		return err
	}
	config := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, RootCAs: m.roots}
	conn, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp", m.address)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(8 * time.Second)); err != nil {
		return err
	}
	if m.mode == "implicit" {
		conn = tls.Client(conn, config)
	}
	s, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer s.Close()
	if m.mode == "starttls" {
		if err = s.StartTLS(config); err != nil {
			return err
		}
	}
	if m.user != "" {
		if err = s.Auth(smtp.PlainAuth("", m.user, m.password, host)); err != nil {
			return err
		}
	}
	if err = s.Mail(m.from); err != nil {
		return err
	}
	if err = s.Rcpt(to); err != nil {
		return err
	}
	message, err := s.Data()
	if err != nil {
		return err
	}
	fromDomain := m.from[strings.LastIndexByte(m.from, '@')+1:]
	_, err = fmt.Fprintf(message, "From: Rumo Insights <%s>\r\nTo: %s\r\nDate: %s\r\nMessage-ID: <%s@%s>\r\nSubject: %s\r\nMIME-Version: 1.0\r\n", m.from, to, time.Now().UTC().Format(time.RFC1123Z), messageID, fromDomain, mime.QEncoding.Encode("utf-8", subject))
	if err != nil {
		return err
	}
	if err = writeBody(message); err != nil {
		return err
	}
	return message.Close()
}

func (a individualLogin) sendPendingInvitation(ctx context.Context) (bool, error) {
	var worked bool
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		var id, org, actor pgtype.UUID
		var email, company string
		var allowed bool
		err := tx.QueryRow(ctx, `SELECT i.id,i.organization_id,i.author_id,i.email,o.name,
            EXISTS(SELECT FROM rumo.usable_account_invitations u WHERE u.id=i.id)
            FROM rumo.account_invitations i JOIN rumo.organizations o ON o.id=i.organization_id
            WHERE i.issuer=$1 AND i.state='pending' AND i.mail_state='queued' AND i.retry_at<=statement_timestamp()
            ORDER BY i.retry_at,i.id LIMIT 1 FOR UPDATE OF i SKIP LOCKED`, a.config.Issuer).Scan(&id, &org, &actor, &email, &company, &allowed)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		state := "cancelled"
		if allowed {
			if err = a.config.Mail.deliver(ctx, email, company, accountInviteURL(a.config.Frontend, id), id); err != nil {
				state = "queued"
			} else {
				state = "delivered"
			}
		}
		_, err = tx.Exec(ctx, `UPDATE rumo.account_invitations SET mail_state=$2,attempts=attempts+1,
            retry_at=clock_timestamp()+interval '1 minute'*least(60,attempts+1) WHERE id=$1`, id, state)
		if err != nil {
			return err
		}
		worked = true
		return recordInviteEvent(ctx, tx, org, actor, id, "identity.invitation_mail_"+state)
	})
	return worked, err
}

func (a individualLogin) runEnrollmentMail(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		for i := 0; i < 50 && ctx.Err() == nil; i++ {
			found, err := a.sendPendingInvitation(ctx)
			if err == nil {
				document, mailErr := a.sendPendingDocumentInvitation(ctx)
				found, err = found || document, mailErr
			}
			if err != nil && ctx.Err() == nil {
				log.Printf("falha ao consultar a fila de convites individuais (%T)", err)
			}
			if err != nil || !found {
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
