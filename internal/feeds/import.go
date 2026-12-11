package feeds

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
	"golang.org/x/sys/unix"
)

var errSuperseded = errors.New("a more recent catalog was already imported")

type Report struct {
	Store      string         `json:"store"`
	Outcome    string         `json:"outcome"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt time.Time      `json:"finished_at"`
	Attempts   int            `json:"attempts"`
	Count      int            `json:"product_count"`
	GroupCount int            `json:"item_group_count"`
	Currencies map[string]int `json:"currencies,omitempty"`
	Error      *ImportError   `json:"error,omitempty"`
}

type Engine struct {
	Fetcher  *Fetcher
	DB       *Database
	Attempts int
	backoff  time.Duration
}

// Run fetches and validates a snapshot. Validate-only runs leave SQLite untouched.
func (e Engine) Run(ctx context.Context, store portal.Store, validateOnly bool) (Report, error) {
	return e.run(ctx, store, validateOnly, max(1, e.Attempts), func() ([]portal.Product, error) {
		return e.Fetcher.Fetch(ctx, store)
	})
}

// RunFile validates an operator-supplied snapshot without making network requests.
func (e Engine) RunFile(ctx context.Context, store portal.Store, filename string, validateOnly bool) (Report, error) {
	return e.run(ctx, store, validateOnly, 1, func() ([]portal.Product, error) {
		return e.Fetcher.readFile(filename, store)
	})
}

func (e Engine) run(ctx context.Context, store portal.Store, validateOnly bool, attempts int, load func() ([]portal.Product, error)) (Report, error) {
	report := Report{Store: store.Slug, StartedAt: time.Now().UTC(), Outcome: "failed"}
	if !validateOnly {
		lock, err := os.OpenFile(e.DB.path+".import.lock", os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			report.Error = &ImportError{Code: "import_lock", Message: "could not open the catalog import lock"}
			report.FinishedAt = time.Now().UTC()
			return report, report.Error
		}
		defer lock.Close()
		if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
			report.Error = &ImportError{Code: "import_busy", Message: "another catalog writer holds the import lock"}
			report.FinishedAt = time.Now().UTC()
			return report, report.Error
		}
	}
	var products []portal.Product
	var err error
	delay := e.backoff
	if delay == 0 {
		delay = time.Second
	}
	for report.Attempts < attempts {
		report.Attempts++
		products, err = load()
		var failure *ImportError
		if !errors.As(err, &failure) || !failure.retry || report.Attempts >= attempts {
			break
		}
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
			delay *= 2
		case <-ctx.Done():
			timer.Stop()
		}
		if ctx.Err() != nil {
			break
		}
	}
	report.FinishedAt = time.Now().UTC()
	if err == nil {
		report.Currencies = map[string]int{}
		groups := map[string]bool{}
		for _, product := range products {
			report.Currencies[product.Currency]++
			if product.ItemGroupID != "" {
				groups[product.ItemGroupID] = true
			}
		}
		report.Count, report.GroupCount = len(products), len(groups)
		report.Outcome = "validated"
		if validateOnly {
			return report, nil
		}
		report.Outcome = "imported"
		err = e.DB.replace(ctx, report, products)
		if err == nil {
			return report, nil
		}
		if errors.Is(err, errSuperseded) {
			report.Outcome = "superseded"
			return report, nil
		}
		report.Outcome = "failed"
	}
	switch {
	case ctx.Err() != nil:
		report.Error = &ImportError{Code: "cancelled", Message: "import was cancelled"}
	case errors.As(err, &report.Error):
	default:
		report.Error = &ImportError{Code: "database", Message: "could not commit the catalog snapshot"}
	}
	if !validateOnly {
		statusCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if statusErr := writeReport(statusCtx, e.DB.db, report); statusErr != nil {
			return report, errors.Join(report.Error, errors.New("could not persist import status"))
		}
	}
	return report, report.Error
}
