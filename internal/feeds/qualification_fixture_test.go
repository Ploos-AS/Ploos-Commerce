package feeds

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestWriteQualificationFixtures creates disposable catalog inputs for the Docker suite.
func TestWriteQualificationFixtures(t *testing.T) {
	dir := os.Getenv("PLOOS_QUAL_FIXTURE_DIR")
	if dir == "" {
		t.Skip("fixture output directory is only set by the acceptance suite")
	}
	for _, stage := range []struct{ name, price string }{{"baseline", "249.00"}, {"candidate", "299.00"}} {
		path := filepath.Join(dir, stage.name+".sqlite3")
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("fixture path must not exist: %s", path)
		}
		db, err := Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		products := catalogFixture(t, "cattees")
		products[0].Price = stage.price
		groups := map[string]bool{}
		for _, product := range products {
			if product.ItemGroupID != "" {
				groups[product.ItemGroupID] = true
			}
		}
		now := time.Now().UTC()
		report := Report{Store: "cattees", StartedAt: now, FinishedAt: now, Count: len(products), GroupCount: len(groups)}
		if err := db.replace(t.Context(), report, products); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
