package merchant

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
	"golang.org/x/sys/unix"
)

const snapshotHeader = 8192
const maximumFeedBytes = 256 << 20

// Source walks a consistent catalog snapshot ordered by store, item group, and ID.
type Source interface {
	WalkProducts(context.Context, []string, func(portal.Product) error) error
}

type Service struct {
	Config *Config
	Source Source
	now    func() time.Time
}

type Report struct {
	Feed   string `json:"feed"`
	Status string `json:"status"`
	Market
	StartedAt      time.Time      `json:"started_at"`
	GeneratedAt    time.Time      `json:"generated_at,omitzero"`
	ValidUntil     time.Time      `json:"valid_until,omitzero"`
	Scanned        int            `json:"scanned"`
	Products       int            `json:"products"`
	Excluded       map[string]int `json:"excluded,omitempty"`
	DisabledBrands []string       `json:"disabled_brands,omitempty"`
	Error          string         `json:"error,omitempty"`
}

type snapshot struct {
	Report
	Fingerprint string `json:"fingerprint"`
	ETag        string `json:"etag"`
}

type FeedInfo struct {
	Key     string   `json:"feed"`
	URL     string   `json:"url"`
	Enabled bool     `json:"enabled"`
	Public  bool     `json:"public"`
	Brands  []string `json:"brands"`
	Market
	LastGood    *Report `json:"last_good,omitempty"`
	LastAttempt *Report `json:"last_attempt,omitempty"`
	Serving     bool    `json:"serving"`
}

func (s Service) clock() time.Time {
	if s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}

func (s Service) Definitions(selection string) []Definition {
	if s.Config == nil {
		return nil
	}
	var selected []Definition
	for _, d := range s.Config.feeds {
		if d.Enabled && (selection == "" || selection == "all" || d.key() == selection) {
			selected = append(selected, d)
		}
	}
	return selected
}

func (s Service) path(d Definition, ext string) string {
	return filepath.Join(s.Config.directory, d.Platform+"-"+d.Name+ext)
}

func (s Service) FeedInfo(diagnostics bool) ([]FeedInfo, error) {
	info := []FeedInfo{}
	if s.Config == nil {
		return info, nil
	}
	for _, d := range s.Config.feeds {
		entry := FeedInfo{Key: d.key(), URL: s.Config.origin + d.Path, Enabled: d.Enabled, Public: d.Public, Brands: d.Brands, Market: d.Market}
		if diagnostics {
			file, header, err := openSnapshot(s.path(d, ".snapshot"))
			if err == nil {
				file.Close()
				entry.LastGood = &header.Report
				entry.Serving = d.Enabled && d.Public && header.Fingerprint == d.fingerprint && s.clock().Before(header.ValidUntil)
			} else if !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			var attempt Report
			if err := readJSON(s.path(d, ".status.json"), &attempt); err == nil {
				entry.LastAttempt = &attempt
			} else if !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		}
		info = append(info, entry)
	}
	return info, nil
}

// WriteSnapshot copies a current generated feed without changing its visibility.
func (s Service) WriteSnapshot(d Definition, destination io.Writer) error {
	file, _, size, err := s.currentSnapshot(d)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = io.Copy(destination, io.NewSectionReader(file, snapshotHeader, size))
	return err
}

func (s Service) currentSnapshot(d Definition) (*os.File, snapshot, int64, error) {
	file, header, err := openSnapshot(s.path(d, ".snapshot"))
	if err != nil {
		return nil, snapshot{}, 0, err
	}
	info, err := file.Stat()
	if err != nil || info.Size() <= snapshotHeader || header.Fingerprint != d.fingerprint ||
		!s.clock().Before(header.ValidUntil) {
		file.Close()
		return nil, snapshot{}, 0, errors.New("feed snapshot is unavailable, expired or does not match the profile")
	}
	return file, header, info.Size() - snapshotHeader, nil
}

func readJSON(path string, out any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func openSnapshot(path string) (*os.File, snapshot, error) {
	var header snapshot
	file, err := os.Open(path)
	if err != nil {
		return nil, header, err
	}
	var prefix [snapshotHeader]byte
	if _, err = io.ReadFull(file, prefix[:]); err == nil {
		err = json.Unmarshal(bytes.TrimSpace(prefix[:]), &header)
	}
	if err != nil {
		file.Close()
		return nil, header, err
	}
	return file, header, nil
}

type sizeWriter struct {
	out     io.Writer
	written int64
}

func (w *sizeWriter) Write(data []byte) (int, error) {
	if w.written+int64(len(data)) > maximumFeedBytes {
		return 0, errors.New("merchant feed exceeds 256 MiB")
	}
	n, err := w.out.Write(data)
	w.written += int64(n)
	return n, err
}

// Generate validates and optionally publishes a complete feed. Failed builds
// leave the previous artifact in place, while diagnostics record the failure.
func (s Service) Generate(ctx context.Context, d Definition, validate bool) (Report, error) {
	now := s.clock()
	report := Report{Feed: d.key(), Market: d.Market, Status: "failed", StartedAt: now, Excluded: map[string]int{}}
	for _, slug := range d.Brands {
		if _, ok := d.stores[slug]; !ok {
			report.DisabledBrands = append(report.DisabledBrands, slug)
		}
	}
	if validate {
		err := s.build(ctx, d, &report, io.Discard)
		if err != nil {
			report.Error = err.Error()
		} else {
			report.Status = "validated"
		}
		return report, err
	}
	if err := os.MkdirAll(s.Config.directory, 0755); err != nil {
		report.Error = err.Error()
		return report, err
	}
	file, err := os.CreateTemp(s.Config.directory, ".merchant-*")
	if err != nil {
		report.Error = err.Error()
		return report, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	hash := sha256.New()
	if _, err = file.Seek(snapshotHeader, io.SeekStart); err == nil {
		err = s.build(ctx, d, &report, io.MultiWriter(file, hash))
	}
	if err == nil {
		report.Status = "generated"
		header := snapshot{Report: report, Fingerprint: d.fingerprint, ETag: hex.EncodeToString(hash.Sum(nil))}
		err = finishSnapshot(file, header)
	}
	if err != nil {
		report.Status, report.Error = "failed", err.Error()
	}
	published, publishErr := s.record(d, file.Name(), &report)
	if publishErr != nil {
		report.Error = publishErr.Error()
		if !published {
			report.Status = "failed"
		}
	}
	return report, errors.Join(err, publishErr)
}

func (s Service) build(ctx context.Context, d Definition, report *Report, destination io.Writer) error {
	if s.Source == nil {
		return errors.New("catalog database is unavailable")
	}
	bounded := &sizeWriter{out: destination}
	buffer := bufio.NewWriterSize(bounded, 64<<10)
	enc, err := newExporter(buffer, d, report.StartedAt)
	if err != nil {
		return err
	}
	var variants variantGroup
	var ids map[string]bool
	maxAge := s.Config.maxAge
	if d.Platform == "pinterest" {
		ids = make(map[string]bool)
		maxAge = min(maxAge, PinterestMaxSourceAge)
	}
	if err := s.Source.WalkProducts(ctx, d.slugs, func(p portal.Product) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		report.Scanned++
		row, reason := prepareItem(p, d, report.StartedAt, maxAge)
		if reason == "" && ids[row.ID] {
			reason = "duplicate_product_id"
		}
		if reason == "" && row.GroupID != "" && (d.Platform == "google" || d.Platform == "microsoft" || d.Platform == "pinterest") {
			reason = variants.check(row)
		}
		if reason != "" {
			report.Excluded[reason]++
			return nil
		}
		if err := enc.write(row); err != nil {
			return err
		}
		if ids != nil {
			ids[row.ID] = true
		}
		report.Products++
		until := p.ImportedAt.Add(maxAge)
		if report.ValidUntil.IsZero() || until.Before(report.ValidUntil) {
			report.ValidUntil = until
		}
		return nil
	}); err != nil {
		return err
	}
	if report.Products == 0 {
		return errors.New("no eligible products; last successful feed retained")
	}
	if err := enc.finish(); err != nil {
		return err
	}
	if err := buffer.Flush(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	report.GeneratedAt = report.StartedAt
	if !s.clock().Before(report.ValidUntil) {
		return errors.New("source expired during feed generation")
	}
	return nil
}

type variantGroup struct {
	id, shape, category string
	seen                map[[4]string]bool
}

func (g *variantGroup) check(row item) string {
	values := [4]string{row.Color, row.Size, row.Gender, row.AgeGroup}
	var shape strings.Builder
	for i, value := range values {
		if value != "" {
			shape.WriteByte(byte('0' + i))
		}
	}
	if g.id != row.GroupID {
		*g = variantGroup{id: row.GroupID, shape: shape.String(), category: row.Category, seen: map[[4]string]bool{}}
	}
	if g.shape != shape.String() || g.category != row.Category {
		return "inconsistent_variant_group"
	}
	if g.seen[values] {
		return "duplicate_variant_attributes"
	}
	g.seen[values] = true
	return ""
}

func finishSnapshot(file *os.File, header snapshot) error {
	data, err := json.Marshal(header)
	if err != nil {
		return err
	}
	if len(data) > snapshotHeader {
		return errors.New("merchant snapshot metadata is too large")
	}
	padding := strings.Repeat(" ", snapshotHeader-len(data))
	if _, err := file.WriteAt(append(data, padding...), 0); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	return file.Close()
}

// Serialize only publication. The costly scan and encoding happen without a lock.
func (s Service) record(d Definition, temp string, report *Report) (bool, error) {
	lock, err := os.OpenFile(s.path(d, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return false, err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return false, err
	}
	var previous Report
	if err := readJSON(s.path(d, ".status.json"), &previous); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	published := false
	if report.Status == "generated" {
		file, old, err := openSnapshot(s.path(d, ".snapshot"))
		if err == nil {
			file.Close()
			if old.StartedAt.After(report.StartedAt) {
				report.Status = "superseded"
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		if report.Status == "generated" {
			if err := os.Rename(temp, s.path(d, ".snapshot")); err != nil {
				return false, err
			}
			published = true
		}
	}
	if previous.StartedAt.After(report.StartedAt) {
		return published, nil
	}
	return published, s.writeStatus(d, *report)
}

func (s Service) writeStatus(d Definition, report Report) error {
	file, err := os.CreateTemp(s.Config.directory, ".merchant-status-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := json.NewEncoder(file).Encode(report); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), s.path(d, ".status.json")); err != nil {
		return fmt.Errorf("publish merchant diagnostics: %w", err)
	}
	return nil
}

// ReadSnapshot opens a fresh private or public export for local preview or validation.
func (s Service) ReadSnapshot(d Definition) (io.ReadCloser, error) {
	file, _, size, err := s.currentSnapshot(d)
	if err != nil {
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{io.NewSectionReader(file, snapshotHeader, size), file}, nil
}
