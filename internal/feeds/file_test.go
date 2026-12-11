package feeds

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
	"golang.org/x/sys/unix"
)

func TestLocalSnapshotAtCatalogScale(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := Open(ctx, filepath.Join(dir, "catalog.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const size = 10000
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	fmt.Fprintf(gz, `<rss xmlns:g="%s"><channel>`, googleNS)
	for i := range size {
		fmt.Fprintf(gz, `<item><g:id>variant-%d</g:id><g:item_group_id>group-%d</g:item_group_id><title>Item</title><description>Fixture product</description><link>https://store.example.test/p</link><g:price>249.00 NOK</g:price><g:availability>in stock</g:availability></item>`, i, i/4)
	}
	fmt.Fprint(gz, "</channel></rss>")
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "download") // Gzip is detected from bytes.
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(data.Bytes())
	fetcher, err := NewFetcher(nil, time.Second, 32<<20, size)
	if err != nil {
		t.Fatal(err)
	}
	engine := Engine{Fetcher: fetcher, DB: db}
	report, err := engine.RunFile(ctx, catTees, path, true)
	if err != nil || report.Outcome != "validated" || report.Count != size || report.GroupCount != size/4 {
		t.Fatalf("validate: %+v; %v", report, err)
	}
	if summaries, err := db.Summaries(ctx); err != nil || len(summaries) != 0 {
		t.Fatalf("validation wrote a catalog: %v; %v", summaries, err)
	}
	report, err = engine.RunFile(ctx, catTees, path, false)
	if err != nil || report.Outcome != "imported" || report.Count != size {
		t.Fatalf("import: %+v; %v", report, err)
	}
	success := report.FinishedAt
	for _, failure := range []struct {
		name string
		data []byte
	}{
		{"empty", []byte("<rss><channel/></rss>")},
		{"malformed", []byte(fixture(t, "malformed.xml"))},
		{"truncated gzip", data.Bytes()[:data.Len()-1]},
	} {
		t.Run(failure.name, func(t *testing.T) {
			write(failure.data)
			report, err := engine.RunFile(ctx, catTees, path, false)
			var failure *ImportError
			if !errors.As(err, &failure) || failure.Code != "invalid_feed" || report.Attempts != 1 {
				t.Fatalf("unexpected failure: %+v; %v", report, err)
			}
			summaries, err := db.Summaries(ctx)
			if err != nil || len(summaries) != 1 || summaries[0].Count != size || !summaries[0].ImportedAt.Equal(success) {
				t.Fatalf("last good catalog changed: %v; %v", summaries, err)
			}
		})
	}
	write([]byte(fixture(t, "spreadshop.xml")))
	dog := portal.Store{Slug: "dogtees"}
	report, err = engine.RunFile(ctx, dog, path, false)
	if err != nil || report.Count != 2 {
		t.Fatalf("import into different store: %+v; %v", report, err)
	}
	summaries, err := db.Summaries(ctx)
	if err != nil || len(summaries) != 2 || summaries[0].Count != size || summaries[1].StoreSlug != "dogtees" || summaries[1].Count != 2 {
		t.Fatalf("catalog isolation failed: %v; %v", summaries, err)
	}
	if err := db.CheckIntegrity(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogWriterLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.sqlite3")
	first, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	lock, err := os.OpenFile(path+".import.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	fetcher, err := NewFetcher(nil, time.Second, 1<<20, 100)
	if err != nil {
		t.Fatal(err)
	}
	report, err := (Engine{Fetcher: fetcher, DB: second}).RunFile(t.Context(), catTees, "testdata/spreadshop.xml", false)
	if err == nil || report.Error == nil || report.Error.Code != "import_busy" || report.Attempts != 0 {
		t.Fatalf("second catalog writer ran: %+v; %v", report, err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	report, err = (Engine{Fetcher: fetcher, DB: second}).RunFile(t.Context(), catTees, "testdata/spreadshop.xml", false)
	if err != nil || report.Outcome != "imported" {
		t.Fatalf("import did not recover after the lock cleared: %+v; %v", report, err)
	}
}
