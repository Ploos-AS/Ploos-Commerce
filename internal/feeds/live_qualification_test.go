//go:build livequalification

package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/merchant"
	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

const catTeesSource = "https://cattees.myspreadshop.no/1351016/products.rss?pushState=false&targetPlatform=google"
const catTeesSourceHost = "cattees.myspreadshop.no"

// TestLiveCatTeesQualification is opt-in and always uses a disposable catalog.
func TestLiveCatTeesQualification(t *testing.T) {
	if os.Getenv("PLOOS_QUALIFY_LIVE") != "1" {
		t.Skip("explicit live qualification is disabled")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	stores, err := portal.LoadStores(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	var store portal.Store
	for _, candidate := range stores {
		if candidate.Slug == "cattees" {
			store = candidate
		}
	}
	store.FeedURL = catTeesSource
	fetcher, err := NewFetcher([]string{catTeesSourceHost}, 45*time.Second, 32<<20, 50000)
	if err != nil {
		t.Fatal(err)
	}
	defer fetcher.client.CloseIdleConnections()
	transport := fetcher.client.Transport
	var status int
	var encoding string
	fetcher.client.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Accept-Encoding") != "gzip" {
			t.Fatal("live request is missing Accept-Encoding: gzip")
		}
		res, err := transport.RoundTrip(req)
		if err != nil {
			t.Logf("Live transport error: %v", err)
		} else {
			status, encoding = res.StatusCode, res.Header.Get("Content-Encoding")
		}
		return res, err
	})
	dir := t.TempDir()
	db, err := Open(ctx, filepath.Join(dir, "catalog.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	engine := Engine{Fetcher: fetcher, DB: db, Attempts: 1}
	var previous map[string]string
	var liveSample portal.Product
	for pass := 1; pass <= 2; pass++ {
		report, err := engine.Run(ctx, store, false)
		if err != nil {
			t.Fatalf("BLOCKER: live import %d failed (HTTP %d, Content-Encoding %q): %v", pass, status, encoding, err)
		}
		if !strings.EqualFold(encoding, "gzip") {
			t.Errorf("NOT TESTED: request accepted gzip, but response encoding was %q", encoding)
		}
		groups := map[string]string{}
		validImages, destinationScope, variants := 0, 0, 0
		var sample portal.Product
		err = db.WalkProducts(ctx, []string{store.Slug}, func(p portal.Product) error {
			groups[p.ID] = p.ItemGroupID
			if p.ItemGroupID != "" {
				variants++
			}
			image, err := url.Parse(p.ImageURL)
			if err == nil && image.Scheme == "https" && image.Hostname() != "" && image.User == nil {
				validImages++
			}
			if portal.VerifiedProductURL(store, p.URL) != "" {
				destinationScope++
				sample = p
			}
			if sample.ID == "" {
				sample = p
			}
			return nil
		})
		if err != nil || len(groups) != report.Count {
			t.Fatalf("BLOCKER: SQLite variant count does not match import report: %v", err)
		}
		page, err := db.Detail(ctx, sample.GroupKey(), sample.ID, 1, 0)
		if err != nil || page.Selected.Product.Price != sample.Price || page.Selected.Product.Currency != sample.Currency {
			t.Fatalf("BLOCKER: product detail lookup did not retain source price and currency: %v", err)
		}
		t.Logf("PASS: pass %d parsed HTTP %d, content encoding %q, %d entries, %d grouped variants, %d source groups, currencies %v",
			pass, status, encoding, report.Count, variants, report.GroupCount, report.Currencies)
		t.Logf("HTTPS image URL syntax: %d/%d; verified storefront URL scope: %d/%d", validImages, report.Count, destinationScope, report.Count)
		if previous != nil {
			if maps.Equal(previous, groups) {
				t.Log("PASS: source product IDs and group assignments matched across two live imports")
			} else {
				t.Error("WARNING: product IDs or group assignments changed between live snapshots; stability could not be confirmed")
			}
		}
		previous = groups
		liveSample = sample
	}
	t.Run("PurchaseDestination", func(t *testing.T) {
		link := portal.VerifiedProductURL(store, liveSample.URL)
		if link == "" {
			t.Skip("NOT TESTED: a scoped product URL and verified CatTees storefront are required")
		}
		shop, _ := url.Parse(store.ShopURL)
		if err := qualifyURL(ctx, link, []string{shop.Hostname()}, "text/html"); err != nil {
			t.Fatal(err)
		}
		t.Log("PASS: sampled purchase destination responded with HTML on the verified storefront host")
	})
	t.Run("ProductImage", func(t *testing.T) {
		hosts := os.Getenv("PLOOS_QUAL_CATTEES_IMAGE_HOSTS")
		if hosts == "" {
			t.Skip("NOT TESTED: approve the product image host before making a live request")
		}
		if err := qualifyURL(ctx, liveSample.ImageURL, strings.Split(hosts, ","), "image/"); err != nil {
			t.Fatal(err)
		}
		t.Log("PASS: sampled source image responded with an image content type")
	})
	t.Run("PrivateMerchantExport", func(t *testing.T) {
		market := merchant.Market{Country: os.Getenv("PLOOS_QUAL_CATTEES_COUNTRY"), Language: os.Getenv("PLOOS_QUAL_CATTEES_LANGUAGE"), Currency: os.Getenv("PLOOS_QUAL_CATTEES_CURRENCY")}
		if store.ShopURL == "" || market.Country == "" || market.Language == "" || market.Currency == "" {
			t.Skip("NOT TESTED: verified CatTees storefront, seller, terms and market are required for a private export")
		}
		configPath := filepath.Join(dir, "merchant.json")
		data, err := json.Marshal(map[string]any{
			"directory": filepath.Join(dir, "exports"),
			"brands":    map[string]merchant.Brand{"cattees": {Enabled: true, Market: market}},
			"feeds":     []merchant.Profile{{Market: market, Name: "cattees", Platform: "json", Enabled: true, Brands: []string{"cattees"}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(configPath, data, 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := merchant.Load(func(key string) string {
			if key == "MERCHANT_FEED_CONFIG" {
				return configPath
			}
			return os.Getenv(key)
		})
		if err != nil {
			t.Fatal(err)
		}
		service := merchant.Service{Config: cfg, Source: db}
		exports := service.Definitions("json/cattees")
		if len(exports) != 1 {
			t.Fatal("expected one private feed profile")
		}
		report, err := service.Generate(ctx, exports[0], false)
		if err != nil {
			t.Fatalf("BLOCKER: private generic export failed: %+v %v", report, err)
		}
		t.Logf("PASS: generated private generic JSON with %d variants; excluding %v", report.Products, report.Excluded)
	})
}

func qualifyURL(ctx context.Context, value string, hosts []string, expectedType string) error {
	client, err := NewFetcher(hosts, 15*time.Second, 1<<20, 1)
	if err != nil {
		return err
	}
	defer client.client.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, value, nil)
	if err != nil {
		return err
	}
	if err := client.validateURL(request.URL); err != nil {
		return err
	}
	request.Header.Set("Range", "bytes=0-1023")
	response, err := client.client.Do(request)
	if err != nil {
		return fmt.Errorf("sample URL request: %w", err)
	}
	defer response.Body.Close()
	if (response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent) ||
		!strings.HasPrefix(strings.ToLower(response.Header.Get("Content-Type")), expectedType) {
		return fmt.Errorf("sample returned HTTP %d, expected content type %s", response.StatusCode, expectedType)
	}
	return nil
}
