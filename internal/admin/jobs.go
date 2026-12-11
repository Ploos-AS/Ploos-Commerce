package admin

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/feeds"
	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

const maxJobs = 12
const snapshotLife = 24 * time.Hour

type job struct {
	ID, Store, Source, State, Checksum, Provenance, Message, Revision string
	Created, Changed, Started, Bytes                                  int64
	Validation, Result                                                *feeds.Report
}

func (j job) Submitted() string { return time.Unix(j.Created, 0).UTC().Format(time.RFC3339) }
func (j job) Duration() string {
	if j.Started == 0 {
		return ""
	}
	return (time.Duration(j.Changed-j.Started) * time.Second).String()
}
func (j job) DisplayState() string {
	if j.State == "Queued import" {
		return "Pending"
	}
	return j.State
}

const jobColumns = "id,store,source,state,checksum,provenance,message,revision,created,changed,started,bytes,validation,result"

type scanner interface{ Scan(...any) error }

func scanJob(row scanner) (job, error) {
	var j job
	var validation, result string
	err := row.Scan(&j.ID, &j.Store, &j.Source, &j.State, &j.Checksum, &j.Provenance, &j.Message, &j.Revision,
		&j.Created, &j.Changed, &j.Started, &j.Bytes, &validation, &result)
	if err == nil && validation != "" {
		err = json.Unmarshal([]byte(validation), &j.Validation)
	}
	if err == nil && result != "" {
		err = json.Unmarshal([]byte(result), &j.Result)
	}
	return j, err
}

func (a *Application) snapshot(id string) string { return filepath.Join(a.root, "snapshot-"+id) }

func sourceRevision(env func(string) string, store portal.Store) string {
	values := []string{store.FeedURL, env(prefix(store.Slug) + "SOURCE_HOSTS"), env("FEED_TRUSTED_HOSTS"),
		store.Market, store.Language, store.Currency, strconv.FormatBool(store.Enabled),
		env(prefix(store.Slug) + "IMPORT_TIMEOUT"), env(prefix(store.Slug) + "IMPORT_MAX_PRODUCTS")}
	data, _ := json.Marshal(values)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func (a *Application) enqueue(ctx context.Context, slug, source string, data io.Reader) error {
	env := a.environment()
	store, ok := findStore(env, slug)
	if !ok || !store.Enabled {
		return errors.New("choose an enabled store")
	}
	if _, err := a.fetcher(env, store, source == "remote"); err != nil {
		return err
	}
	id := randomToken()
	path := a.snapshot(id)
	if data != nil {
		if err := a.saveUpload(path, data); err != nil {
			return err
		}
	}
	now := time.Now().Unix()
	err := withState(ctx, a.state, func(tx *sql.Tx) error {
		var exists, pending int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(store=?),0) FROM job WHERE
			state IN ('Pending','Validating','Awaiting approval','Queued import','Importing')`, slug).Scan(&pending, &exists); err != nil {
			return err
		}
		if exists > 0 || pending >= maxJobs {
			return errors.New("a store job is already open or the import queue is full")
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO job(id,store,source,state,created,changed,revision) VALUES(?,?,?,'Pending',?,?,?)",
			id, slug, source, now, now, sourceRevision(env, store)); err != nil {
			return err
		}
		return auditEvent(ctx, tx, "feed_validation_requested", slug)
	})
	if err != nil {
		if data != nil {
			_ = os.Remove(path)
		}
		return err
	}
	a.notify()
	return nil
}

func (a *Application) saveUpload(path string, data io.Reader) error {
	// Limit simultaneous uploads independently of the persisted job queue.
	file, err := os.OpenFile(filepath.Join(a.root, "upload.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	if !tryFileLock(file) {
		return errors.New("another upload is in progress")
	}
	target, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	size, writeErr := io.Copy(target, io.LimitReader(data, a.options.MaxBytes+1))
	closeErr := target.Close()
	if writeErr != nil || closeErr != nil || size == 0 || size > a.options.MaxBytes {
		_ = os.Remove(path)
		return errors.New("upload is empty, incomplete or exceeds the input limit")
	}
	return nil
}

func (a *Application) upload(w http.ResponseWriter, r *http.Request, csrf string) {
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(time.Now().Add(time.Minute))
	_ = controller.SetWriteDeadline(time.Now().Add(time.Minute + 5*time.Second))
	r.Body = http.MaxBytesReader(w, r.Body, a.options.MaxBytes+(64<<10))
	reader, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "Invalid upload", http.StatusBadRequest)
		return
	}
	readField := func(name string) (string, error) {
		part, err := reader.NextPart()
		if err != nil || part.FormName() != name || part.FileName() != "" {
			return "", errors.New("invalid upload form")
		}
		bytes, err := io.ReadAll(io.LimitReader(part, 257))
		if err != nil || len(bytes) > 256 {
			return "", errors.New("invalid upload field")
		}
		return string(bytes), nil
	}
	token, err := readField("csrf")
	if err != nil || !hmac.Equal([]byte(token), []byte(csrf)) {
		http.Error(w, "Invalid CSRF token", http.StatusForbidden)
		return
	}
	slug, err := readField("store")
	if err != nil {
		http.Error(w, "Invalid store field", http.StatusBadRequest)
		return
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "feed" || part.FileName() == "" {
		http.Error(w, "Select an authorized RSS or gzip feed file", http.StatusBadRequest)
		return
	}
	if err := a.enqueue(r.Context(), slug, "upload", part); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/admin/imports", http.StatusSeeOther)
}

func (a *Application) approve(ctx context.Context, id, expected string) error {
	var slug string
	now := time.Now()
	err := withState(ctx, a.state, func(tx *sql.Tx) error {
		j, err := scanJob(tx.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM job WHERE id=?", id))
		if err != nil || j.State != "Awaiting approval" || j.Checksum == "" || j.Checksum != expected ||
			now.Sub(time.Unix(j.Changed, 0)) >= snapshotLife {
			return errors.New("this exact snapshot is no longer awaiting approval")
		}
		env := a.environment()
		store, ok := findStore(env, j.Store)
		if !ok || !store.Enabled || j.Revision != sourceRevision(env, store) {
			return errors.New("store feed settings changed; cancel and validate another snapshot")
		}
		slug = j.Store
		if err := affected(tx.ExecContext(ctx, "UPDATE job SET state='Queued import',changed=? WHERE id=? AND state='Awaiting approval'", now.Unix(), id)); err != nil {
			return err
		}
		return auditEvent(ctx, tx, "import_approved", slug)
	})
	if err == nil {
		a.notify()
	}
	return err
}

func (a *Application) cancelJob(ctx context.Context, id string) error {
	err := withState(ctx, a.state, func(tx *sql.Tx) error {
		var store string
		if err := tx.QueryRowContext(ctx, "SELECT store FROM job WHERE id=?", id).Scan(&store); err != nil {
			return err
		}
		if err := affected(tx.ExecContext(ctx, "UPDATE job SET state='Cancelled',changed=? WHERE id=? AND state IN ('Pending','Awaiting approval','Queued import')",
			time.Now().Unix(), id)); err != nil {
			return err
		}
		return auditEvent(ctx, tx, "job_cancelled", store)
	})
	if err == nil {
		_ = os.Remove(a.snapshot(id))
	}
	return err
}

func (a *Application) notify() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

func (a *Application) claim(ctx context.Context) (job, error) {
	var j job
	err := withState(ctx, a.state, func(tx *sql.Tx) error {
		var err error
		j, err = scanJob(tx.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM job WHERE state IN ('Pending','Queued import') ORDER BY changed,id LIMIT 1"))
		if err != nil {
			return err
		}
		next := "Validating"
		if j.State == "Queued import" {
			next = "Importing"
		}
		j.State = next
		j.Started = time.Now().Unix()
		return affected(tx.ExecContext(ctx, "UPDATE job SET state=?,started=?,changed=? WHERE id=?", next, j.Started, j.Started, j.ID))
	})
	return j, err
}

func (a *Application) work(ctx context.Context) {
	defer close(a.workerDone)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.wake:
		case <-ticker.C:
		}
		a.clean(ctx)
		for ctx.Err() == nil {
			j, err := a.claim(ctx)
			if err != nil {
				if !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil {
					log.Print("Commerce Admin job queue unavailable")
				}
				break
			}
			a.runJob(ctx, j)
		}
	}
}

func (a *Application) runJob(ctx context.Context, j job) {
	phase := j.State
	err := a.executeJob(ctx, &j)
	event := "feed_validated"
	if phase == "Importing" {
		event = "import_completed"
	}
	switch {
	case ctx.Err() != nil:
		j.State, j.Message, event = "Interrupted", "Application stopped; inspect the latest catalog attempt before retrying.", "job_interrupted"
	case err != nil:
		j.State, j.Message = "Failed", err.Error()
		if phase == "Importing" {
			event = "import_failed"
		} else {
			event = "feed_validation_failed"
		}
	case phase == "Importing":
		j.State = "Completed"
	default:
		j.State = "Awaiting approval"
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err = withState(saveCtx, a.state, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(saveCtx, `UPDATE job SET state=?,changed=?,checksum=?,bytes=?,provenance=?,validation=?,result=?,message=? WHERE id=?`,
			j.State, time.Now().Unix(), j.Checksum, j.Bytes, j.Provenance, jsonReport(j.Validation), jsonReport(j.Result),
			j.Message, j.ID); err != nil {
			return err
		}
		return auditEvent(saveCtx, tx, event, j.Store)
	})
	if err != nil {
		log.Print("Commerce Admin could not persist job outcome")
		return
	}
	if j.State != "Awaiting approval" {
		_ = os.Remove(a.snapshot(j.ID))
	}
}

func jsonReport(report *feeds.Report) string {
	if report == nil {
		return ""
	}
	data, _ := json.Marshal(report)
	return string(data)
}

func (a *Application) executeJob(ctx context.Context, j *job) error {
	env := a.environment()
	store, exists := findStore(env, j.Store)
	if !exists || !store.Enabled || j.Revision != sourceRevision(env, store) {
		return errors.New("store feed settings changed since validation was requested")
	}
	fetcher, err := a.fetcher(env, store, j.Source == "remote")
	if err != nil {
		return err
	}
	path := a.snapshot(j.ID)
	engine := feeds.Engine{Fetcher: fetcher, DB: a.catalog, Attempts: 1}
	if j.State == "Importing" {
		a.change.Lock()
		defer a.change.Unlock()
		env := a.environment()
		current, _ := findStore(env, j.Store)
		if j.Revision != sourceRevision(env, current) {
			return errors.New("store feed settings changed before import")
		}
		actual, _, err := checksum(path)
		if err != nil || j.Checksum == "" || j.Checksum != actual {
			return errors.New("approved snapshot is missing or its checksum changed")
		}
		report, err := engine.RunFile(ctx, current, path, false)
		j.Result = &report
		if err == nil && report.Outcome != "imported" {
			return errors.New("another import superseded this snapshot")
		}
		return err
	}
	if j.Source == "remote" {
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return errors.New("cannot create the temporary feed snapshot")
		}
		var meta feeds.SourceMetadata
		var fetchErr error
		if a.download != nil {
			meta, fetchErr = a.download(ctx, fetcher, store, file)
		} else {
			meta, fetchErr = fetcher.Download(ctx, store, file)
		}
		closeErr := file.Close()
		if fetchErr != nil {
			return fetchErr
		}
		if closeErr != nil {
			return errors.New("cannot save the temporary feed snapshot")
		}
		j.Provenance = fmt.Sprintf("HTTPS host %s · Cache age %s · Response date %s · Last-Modified %s", meta.Host, meta.Age, meta.Date, meta.LastModified)
	} else {
		j.Provenance = "Operator uploaded an authorized feed. Upstream freshness needs independent confirmation."
	}
	j.Checksum, j.Bytes, err = checksum(path)
	if err != nil {
		return errors.New("cannot checksum the feed snapshot")
	}
	report, err := engine.RunFile(ctx, store, path, true)
	j.Validation = &report
	if err == nil && store.Currency != "" && (len(report.Currencies) != 1 || report.Currencies[store.Currency] != report.Count) {
		return errors.New("snapshot currency does not match the configured store currency")
	}
	return err
}

func checksum(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(f, 32<<20+1))
	if err == nil && size > 32<<20 {
		err = errors.New("snapshot exceeds the byte limit")
	}
	return hex.EncodeToString(hash.Sum(nil)), size, err
}

func (a *Application) clean(ctx context.Context) {
	now := time.Now()
	if _, err := a.state.ExecContext(ctx, "UPDATE job SET state='Cancelled',message='Snapshot approval expired.',changed=? WHERE state='Awaiting approval' AND changed<?",
		now.Unix(), now.Add(-snapshotLife).Unix()); err != nil {
		return
	}
	entries, err := os.ReadDir(a.root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		id, ok := strings.CutPrefix(entry.Name(), "snapshot-")
		if !ok || entry.IsDir() {
			continue
		}
		var state string
		err := a.state.QueryRowContext(ctx, "SELECT state FROM job WHERE id=?", id).Scan(&state)
		if errors.Is(err, sql.ErrNoRows) {
			if info, err := entry.Info(); err == nil && now.Sub(info.ModTime()) > time.Hour {
				_ = os.Remove(a.snapshot(id))
			}
			continue
		}
		switch state {
		case "Completed", "Failed", "Cancelled", "Interrupted":
			_ = os.Remove(a.snapshot(id))
		}
	}
}
