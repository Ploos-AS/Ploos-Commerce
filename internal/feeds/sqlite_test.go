package feeds

import (
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

func TestImportPersistence(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "commerce catalog.sqlite3")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reader, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	valid := fixture(t, "spreadshop.xml")
	body := valid
	calls := 0
	f := testFetcher(t, 1<<20, func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return response(http.StatusServiceUnavailable, "temporary error"), nil
		}
		return response(http.StatusOK, body), nil
	})
	engine := Engine{Fetcher: f, DB: db, Attempts: 3, backoff: time.Millisecond}
	report, err := engine.Run(ctx, catTees, false)
	if err != nil || report.Attempts != 2 || report.Count != 2 || report.GroupCount != 1 ||
		report.Currencies["NOK"] != 1 || report.Currencies["EUR"] != 1 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	initial, err := reader.Product(ctx, "cattees", "shirt-black")
	if err != nil || initial.Currency != "NOK" || initial.ImportedAt.IsZero() {
		t.Fatalf("product=%+v err=%v", initial, err)
	}
	other := catTees
	other.Slug = "dogtees"
	if _, err := engine.Run(ctx, other, false); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{fixture(t, "malformed.xml"), fixture(t, "error.html")} {
		body = bad
		if report, err := engine.Run(ctx, catTees, false); err == nil || report.Outcome != "failed" {
			t.Fatalf("bad input was accepted: %+v %v", report, err)
		}
		old, err := reader.Product(ctx, "cattees", "shirt-black")
		if err != nil || !old.ImportedAt.Equal(initial.ImportedAt) {
			t.Fatalf("catalog changed after failed import: %+v %v", old, err)
		}
	}
	reports, err := reader.Reports(ctx)
	if err != nil || len(reports) != 2 || reports[0].Error == nil || reports[0].Outcome != "failed" {
		t.Fatalf("reports=%+v err=%v", reports, err)
	}

	// Fail during INSERT, after the transaction has deleted the old rows.
	start := time.Now().UTC()
	failed := Report{Store: "cattees", StartedAt: start, FinishedAt: start, Count: 2}
	if err := db.replace(ctx, failed, []portal.Product{initial, initial}); err == nil {
		t.Fatal("expected a rollback on duplicate ID")
	}
	products, err := reader.List(ctx, "cattees", 50, 0)
	if err != nil || len(products) != 2 {
		t.Fatalf("products=%d err=%v", len(products), err)
	}
	body = strings.Replace(valid, "shirt-black</g:id>", "replacement</g:id>", 1)
	if _, err := engine.Run(ctx, catTees, true); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Product(ctx, "cattees", "shirt-black"); err != nil {
		t.Fatalf("validate changed the database: %v", err)
	}
	if _, err := engine.Run(ctx, catTees, false); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Product(ctx, "cattees", "shirt-black"); err == nil {
		t.Fatal("old product survived a successful replacement")
	}
	if _, err := reader.Product(ctx, "cattees", "replacement"); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Product(ctx, "dogtees", "shirt-black"); err != nil {
		t.Fatalf("replacement affected another store: %v", err)
	}
	if err := db.replace(ctx, failed, []portal.Product{initial}); !errors.Is(err, errSuperseded) {
		t.Fatalf("stale write: %v", err)
	}
	snapshots, err := reader.Summaries(ctx)
	if err != nil || len(snapshots) != 2 || !snapshots[0].ImportedAt.After(initial.ImportedAt) {
		t.Fatalf("snapshots=%+v err=%v", snapshots, err)
	}
}

func TestWalkProductsUsesStoreAndGroupOrder(t *testing.T) {
	db := catalogDatabase(t)
	now := time.Now().UTC()
	products := []portal.Product{
		{StoreSlug: "cattees", ID: "z", ItemGroupID: "a"},
		{StoreSlug: "cattees", ID: "a", ItemGroupID: "b"},
	}
	replaceProducts(t, db, products, now)
	replaceProducts(t, db, []portal.Product{{StoreSlug: "dogtees", ID: "z", ItemGroupID: "a"}}, now)
	var ids []string
	err := db.WalkProducts(t.Context(), []string{"cattees"}, func(p portal.Product) error {
		ids = append(ids, p.ID)
		return nil
	})
	if err != nil || !slices.Equal(ids, []string{"z", "a"}) {
		t.Fatalf("product stream=%v err=%v", ids, err)
	}
}
