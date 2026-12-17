package store

import (
	"context"
	"database/sql"
	"time"
)

// AuditEntry is one action in the audit log. Admin is empty for an action taken from the command line.
type AuditEntry struct {
	Day    string
	Admin  string
	Action string
	Target string
}

// Audit is an action for the audit log, taken on Day. An Admin of 0 is the command line.
type Audit struct {
	Admin  AdminID
	Action string
	Target string
	Day    time.Time
}

// AppendAudit adds an action, taken today, to the append-only audit log. An admin of 0 is the command line.
func (store *Store) AppendAudit(ctx context.Context, admin AdminID, action, target string, today time.Time) error {
	return appendAudit(ctx, store.database, Audit{Admin: admin, Action: action, Target: target, Day: today})
}

func appendAudit(ctx context.Context, database querier, audit Audit) error {
	_, err := database.ExecContext(ctx,
		"INSERT INTO audit_log (on_day, admin_id, action, target) VALUES (?, ?, ?, ?)",
		day(audit.Day), sql.Null[AdminID]{V: audit.Admin, Valid: audit.Admin != 0}, audit.Action, audit.Target,
	)
	return err
}

// AuditLog lists the latest entries, newest first.
func (store *Store) AuditLog(ctx context.Context, limit int) ([]AuditEntry, error) {
	rows, err := store.database.QueryContext(ctx, `
		SELECT audit_log.on_day, coalesce(admins.name, ''), audit_log.action, audit_log.target
		FROM audit_log LEFT JOIN admins ON admins.id = audit_log.admin_id
		ORDER BY audit_log.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	return scanAll(rows, func(rows *sql.Rows) (AuditEntry, error) {
		var entry AuditEntry
		err := rows.Scan(&entry.Day, &entry.Admin, &entry.Action, &entry.Target)
		return entry, err
	})
}

type Breach struct {
	NoticedOn  string
	RecordedOn string
	Admin      string
	Summary    string
}

// RecordBreach adds a breach, noticed on a YYYY-MM-DD day, to the append-only breach log, records audit's entry for it with it, and returns its number.
func (store *Store) RecordBreach(ctx context.Context, admin AdminID, noticedOn, summary string, today time.Time, audit func(breach int64) Audit) (int64, error) {
	return inTransaction(ctx, store.database, func(transaction *sql.Tx) (int64, error) {
		var id int64
		if err := transaction.QueryRowContext(ctx,
			"INSERT INTO breaches (noticed_on, recorded_on, admin_id, summary) VALUES (?, ?, ?, ?) RETURNING id",
			noticedOn, day(today), admin, summary,
		).Scan(&id); err != nil {
			return 0, err
		}
		return id, appendAudit(ctx, transaction, audit(id))
	})
}

// Breaches lists every breach, newest first.
func (store *Store) Breaches(ctx context.Context) ([]Breach, error) {
	rows, err := store.database.QueryContext(ctx, `
		SELECT breaches.noticed_on, breaches.recorded_on, admins.name, breaches.summary
		FROM breaches JOIN admins ON admins.id = breaches.admin_id
		ORDER BY breaches.id DESC`)
	if err != nil {
		return nil, err
	}
	return scanAll(rows, func(rows *sql.Rows) (Breach, error) {
		var breach Breach
		err := rows.Scan(&breach.NoticedOn, &breach.RecordedOn, &breach.Admin, &breach.Summary)
		return breach, err
	})
}

// scanAll reads every row and closes them.
func scanAll[T any](rows *sql.Rows, scan func(*sql.Rows) (T, error)) ([]T, error) {
	defer rows.Close()
	values := []T{}
	for rows.Next() {
		value, err := scan(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}
