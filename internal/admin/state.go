package admin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"

	"golang.org/x/sys/unix"
	"path/filepath"
	"time"
)

const stateSchema = `
CREATE TABLE setting (name TEXT PRIMARY KEY, value TEXT NOT NULL) WITHOUT ROWID;
CREATE TABLE audit (id INTEGER PRIMARY KEY, at TEXT NOT NULL, actor TEXT NOT NULL, event TEXT NOT NULL, subject TEXT NOT NULL);
CREATE TABLE job (
	id TEXT PRIMARY KEY, store TEXT NOT NULL, source TEXT NOT NULL, state TEXT NOT NULL,
	created INTEGER NOT NULL, changed INTEGER NOT NULL, started INTEGER NOT NULL DEFAULT 0,
	checksum TEXT NOT NULL DEFAULT '', bytes INTEGER NOT NULL DEFAULT 0,
	provenance TEXT NOT NULL DEFAULT '', validation TEXT NOT NULL DEFAULT '', result TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '', revision TEXT NOT NULL
) WITHOUT ROWID;
CREATE INDEX job_queue ON job(state,created);
CREATE UNIQUE INDEX one_store_job ON job(store) WHERE state IN ('Pending','Validating','Awaiting approval','Queued import','Importing');
CREATE TABLE collection (
	slug TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL, cover TEXT NOT NULL,
	published INTEGER NOT NULL, brands TEXT NOT NULL, products TEXT NOT NULL
) WITHOUT ROWID;
PRAGMA user_version=1;
`

func openState(ctx context.Context, path string) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: absolute, RawQuery: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := migrateState(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func migrateState(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err := tx.ExecContext(ctx, stateSchema); err != nil {
			return err
		}
	case 1:
	default:
		return fmt.Errorf("unsupported Commerce Admin schema version %d", version)
	}
	return tx.Commit()
}

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func auditEvent(ctx context.Context, db executor, event, subject string) error {
	// Event subjects are stable application identifiers, never user-entered credentials,
	// provider URLs, submitted field values or raw upstream error text.
	actor := "operator"
	if event == "login_failed" {
		actor = "anonymous"
	}
	_, err := db.ExecContext(ctx, "INSERT INTO audit(at,actor,event,subject) VALUES(?,?,?,?)",
		time.Now().UTC().Format(time.RFC3339), actor, event, subject)
	return err
}

func withState(ctx context.Context, db *sql.DB, work func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := work(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func affected(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return errors.New("record has changed or is unavailable")
	}
	return err
}

func tryFileLock(file *os.File) bool {
	return unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB) == nil
}
