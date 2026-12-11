package merchant

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/feeds"
	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

type fixtureSource struct {
	items []portal.Product
	err   error
}

func (f *fixtureSource) WalkProducts(_ context.Context, stores []string, visit func(portal.Product) error) error {
	for _, p := range f.items {
		if slices.Contains(stores, p.StoreSlug) {
			if err := visit(p); err != nil {
				return err
			}
		}
	}
	return f.err
}

var market = Market{Country: "NO", Language: "nb", Currency: "NOK"}
var fixtureStores = []portal.Store{
	{Slug: "cattees", Name: "CatTees", ShopURL: "https://shop.example.test/cats", Seller: "Fixture seller", TermsURL: "https://shop.example.test/terms"},
	{Slug: "dogtees", Name: "DogTees", ShopURL: "https://shop.example.test/dogs", Seller: "Fixture seller", TermsURL: "https://shop.example.test/terms"},
	{Slug: "cacotopia", Name: "Cacotopia"},
}

func profile(platform, name string, brands ...string) Profile {
	return Profile{Market: market, Name: name, Platform: platform, Brands: brands, Enabled: true, Public: true, Approved: true,
		VerifiedHost: "shop.example.test", Seller: "Fixture seller"}
}

func rawConfig(directory string, profiles ...Profile) configFile {
	return configFile{BasePath: "/merchant-data", Directory: directory, MaxAge: "24h", Feeds: profiles, Brands: map[string]Brand{
		"cattees": {Enabled: true, Market: market, Name: "CatTees", Categories: map[string]Category{
			"Apparel & Accessories > Clothing": {Google: "166", ProductType: "T-skjorter > Katter", Apparel: true},
		}},
		"dogtees":   {Enabled: true, Market: market},
		"cacotopia": {Enabled: false},
	}}
}

func loadFixtureConfig(t *testing.T, raw configFile) *Config {
	t.Helper()
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := parseConfig(data, "https://portal.example.test", t.TempDir(), fixtureStores)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func productsFixture(t *testing.T, now time.Time) []portal.Product {
	t.Helper()
	file, err := os.Open("testdata/catalog.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	cats, err := (feeds.Decoder{}).DecodeXML(file, fixtureStores[0])
	if err != nil {
		t.Fatal(err)
	}
	for i := range cats {
		cats[i].ImportedAt = now.Add(-time.Hour)
	}
	dogs := slices.Clone(cats)
	for i := range dogs {
		dogs[i].StoreSlug = "dogtees"
		dogs[i].URL = strings.Replace(dogs[i].URL, "/cats/", "/dogs/", 1)
	}
	return append(cats, dogs...)
}

func requestFeed(s Service, method, path string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.Handler(http.NotFoundHandler()).ServeHTTP(w, req)
	return w
}

func TestPlatformExports(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	profiles := []Profile{}
	for _, name := range []string{"google", "pinterest", "microsoft", "meta", "json"} {
		profiles = append(profiles, profile(name, "cattees", "cattees"))
	}
	profiles = append(profiles, profile("json", "combined", "cattees", "dogtees", "cacotopia"))
	cfg := loadFixtureConfig(t, rawConfig(t.TempDir(), profiles...))
	service := Service{Config: cfg, Source: &fixtureSource{items: productsFixture(t, now)}, now: func() time.Time { return now }}
	firstID := merchantID("p", "cattees", "tee-1")
	firstGroup := merchantID("g", "cattees", "tee")
	for _, d := range service.Definitions("all") {
		t.Run(d.key(), func(t *testing.T) {
			report, err := service.Generate(t.Context(), d, false)
			count := 2
			if d.Name == "combined" {
				count = 4
			}
			if err != nil || report.Products != count || !report.ValidUntil.Equal(now.Add(23*time.Hour)) {
				t.Fatalf("report=%+v err=%v", report, err)
			}
			w := requestFeed(service, http.MethodGet, d.Path, nil)
			data := w.Body.String()
			if w.Code != 200 || w.Header().Get("Content-Type") != formats[d.Platform].mime ||
				w.Header().Get("X-Feed-Product-Count") == "" || w.Header().Get("Last-Modified") == "" {
				t.Fatalf("HTTP %d %v %s", w.Code, w.Header(), data)
			}
			if d.Platform == "pinterest" {
				if valid, err := ValidatePinterestCSV(strings.NewReader(data)); err != nil || valid != count {
					t.Fatalf("Pinterest CSV validation: %d rows, %v", valid, err)
				}
				rows, err := csv.NewReader(strings.NewReader(data)).ReadAll()
				if err != nil {
					t.Fatal(err)
				}
				for _, invalid := range []struct {
					column, value, problem string
				}{
					{"id", rows[1][0], "duplicate id"},
					{"price", "0 NOK", "price or currency"},
					{"availability", "backorder", "availability"},
					{"image_link", "https://img.example.test/a,b.png", "image_link"},
					{"link", "file:///product", "link"},
					{"size", "", "inconsistent_variant_group"},
				} {
					changed := slices.Clone(rows[2])
					changed[slices.Index(rows[0], invalid.column)] = invalid.value
					var csvData strings.Builder
					if err := csv.NewWriter(&csvData).WriteAll([][]string{rows[0], rows[1], changed}); err != nil {
						t.Fatal(err)
					}
					if _, err := ValidatePinterestCSV(strings.NewReader(csvData.String())); err == nil || !strings.Contains(err.Error(), invalid.problem) {
						t.Errorf("%s: unexpected validation result %v", invalid.column, err)
					}
				}
			}

			switch d.Platform {
			case "google":
				var doc struct {
					Version string `xml:"version,attr"`
					Items   []struct {
						ID           string `xml:"http://base.google.com/ns/1.0 id"`
						Group        string `xml:"http://base.google.com/ns/1.0 item_group_id"`
						Availability string `xml:"http://base.google.com/ns/1.0 availability"`
						Price        string `xml:"http://base.google.com/ns/1.0 price"`
						Image        string `xml:"http://base.google.com/ns/1.0 image_link"`
						Condition    string `xml:"http://base.google.com/ns/1.0 condition"`
						Identifier   string `xml:"http://base.google.com/ns/1.0 identifier_exists"`
						MPN          string `xml:"http://base.google.com/ns/1.0 mpn"`
						Title        string `xml:"title"`
						Description  string `xml:"description"`
						Link         string `xml:"link"`
					} `xml:"channel>item"`
				}
				if err := xml.Unmarshal([]byte(data), &doc); err != nil {
					t.Fatal(err)
				}
				if doc.Version != "2.0" || len(doc.Items) != 2 {
					t.Fatalf("RSS %+v", doc)
				}
				a, b := doc.Items[0], doc.Items[1]
				if a.ID != firstID || a.Group != firstGroup || b.Group != firstGroup ||
					a.Availability != "in_stock" || a.Price != "249.90 NOK" || a.Condition != "new" || a.Identifier != "no" ||
					a.Image == "" || b.MPN != "FIXTURE-BLUE" || a.Title != `Katt & Måne, "Rød"` ||
					!strings.Contains(a.Description, "æ, ø og å & en katt < 5") || !strings.Contains(a.Link, "color=red&size=m") {
					t.Fatalf("RSS items: %+v", doc.Items)
				}
			case "json":
				var doc struct {
					Market
					GeneratedAt time.Time `json:"generated_at"`
					Products    []item    `json:"products"`
				}
				if err := json.Unmarshal([]byte(data), &doc); err != nil {
					t.Fatal(err)
				}
				if len(doc.Products) != count || doc.Market != market || !doc.GeneratedAt.Equal(now) {
					t.Fatalf("JSON metadata: %+v", doc)
				}
				first := doc.Products[0]
				if first.ID != firstID || first.GroupID != firstGroup || first.Seller != "Fixture seller" || first.Terms == "" {
					t.Fatalf("JSON item: %+v", first)
				}
				if count == 4 {
					other := doc.Products[2]
					if other.ID == first.ID || other.GroupID == first.GroupID || len(report.DisabledBrands) != 1 || other.Store != "dogtees" {
						t.Fatalf("combined profile failed store isolation: %+v %+v", doc, report)
					}
				}
			default:
				reader := csv.NewReader(strings.NewReader(data))
				if d.Platform == "microsoft" {
					reader.Comma = '\t'
					reader.LazyQuotes = true
					if strings.Contains(data, "\t\n") {
						t.Fatal("Microsoft TSV has trailing tabs")
					}
				}
				rows, err := reader.ReadAll()
				if err != nil || len(rows) != 3 {
					t.Fatalf("rows=%+v err=%v", rows, err)
				}
				fields := map[string]string{}
				for i, k := range rows[0] {
					fields[k] = rows[1][i]
				}
				for _, k := range []string{"id", "title", "description", "link", "image_link", "price", "condition", "availability", "brand", "item_group_id", "color", "size"} {
					if fields[k] == "" {
						t.Errorf("missing field %s", k)
					}
				}
				if fields["id"] != firstID || fields["item_group_id"] != firstGroup || fields["availability"] != "in stock" ||
					fields["title"] != `Katt & Måne, "Rød"` || fields["price"] != "249.90 NOK" {
					t.Fatalf("unexpected fields: %v", fields)
				}
				if d.Platform == "microsoft" && (fields["product_category"] != "166" || fields["identifier_exists"] != "FALSE" ||
					rows[2][len(rows[2])-1] != "259.00 NOK") {
					t.Fatalf("Microsoft TSV fields: %v", fields)
				}
			}
			etag := w.Header().Get("ETag")
			if etag == "" || requestFeed(service, http.MethodGet, d.Path, map[string]string{"If-None-Match": etag}).Code != 304 {
				t.Fatal("feed conditional GET failed")
			}
			head := requestFeed(service, http.MethodHead, d.Path, nil)
			if head.Code != 200 || head.Body.Len() != 0 {
				t.Fatal("feed HEAD failed")
			}
		})
	}
}

func TestEligibilityAndLastKnownGood(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	configuration := rawConfig(dir, profile("json", "cattees", "cattees"))
	cfg := loadFixtureConfig(t, configuration)
	valid := productsFixture(t, now)[:2]
	source := &fixtureSource{items: slices.Clone(valid)}
	for i, change := range []func(*portal.Product){
		func(p *portal.Product) { p.Currency = "EUR" },
		func(p *portal.Product) { p.ImportedAt = now.Add(-25 * time.Hour) },
		func(p *portal.Product) { p.URL = "https://shop.example.test/dogs/product" },
		func(p *portal.Product) { p.URL = "https://unverified.example.test/cats/product" },
		func(p *portal.Product) { p.URL = fixtureStores[0].ShopURL },
		func(p *portal.Product) { p.ImageURL = "" },
		func(p *portal.Product) { p.Title = "" },
	} {
		p := valid[0]
		p.ID += string(rune('a' + i))
		change(&p)
		source.items = append(source.items, p)
	}
	service := Service{Config: cfg, Source: source, now: func() time.Time { return now }}
	d := service.Definitions("all")[0]
	report, err := service.Generate(t.Context(), d, true)
	if err != nil || report.Status != "validated" || report.Products != 2 || report.Excluded["currency"] != 1 ||
		report.Excluded["stale"] != 1 || report.Excluded["purchase_url"] != 3 || report.Excluded["image_url"] != 1 ||
		report.Excluded["invalid_fields"] != 1 {
		t.Fatalf("validation: %+v %v", report, err)
	}
	if w := requestFeed(service, http.MethodGet, d.Path, nil); w.Code != 503 {
		t.Fatal("validation published a feed")
	}
	if _, err := service.Generate(t.Context(), d, false); err != nil {
		t.Fatal(err)
	}
	old := requestFeed(service, http.MethodGet, d.Path, nil).Body.String()
	now = now.Add(time.Minute)
	replacement := slices.Clone(valid)
	replacement[0].Price = "349.90"
	source.items = replacement
	source.err = errors.New("fixture read interrupted")
	if _, err := service.Generate(t.Context(), d, false); err == nil {
		t.Fatal("broken snapshot exported")
	}
	if got := requestFeed(service, http.MethodGet, d.Path, nil).Body.String(); got != old {
		t.Fatal("failed generation replaced the last good feed")
	}
	info, err := service.FeedInfo(true)
	if err != nil || !info[0].Serving || info[0].LastAttempt.Status != "failed" || info[0].LastGood.Products != 2 {
		t.Fatalf("diagnostics: %+v %v", info, err)
	}
	now = now.Add(time.Minute)
	source.err = nil
	if _, err := service.Generate(t.Context(), d, false); err != nil {
		t.Fatal(err)
	}
	w := requestFeed(service, http.MethodGet, d.Path, nil)
	if w.Code != 200 || !json.Valid(w.Body.Bytes()) || !strings.Contains(w.Body.String(), "349.90") {
		t.Fatalf("generation did not replace the complete feed: %d %s", w.Code, w.Body.String())
	}
	if requestFeed(service, http.MethodPost, d.Path, nil).Code != 405 ||
		requestFeed(service, http.MethodGet, "/feeds/json/cattees.json", nil).Code != 404 {
		t.Fatal("incorrect method or route")
	}
	configuration.Brands["cattees"] = Brand{}
	disabled := Service{Config: loadFixtureConfig(t, configuration)}
	if requestFeed(disabled, http.MethodGet, d.Path, nil).Code != 404 {
		t.Fatal("disabled brand still served")
	}
	now = now.Add(24 * time.Hour)
	if requestFeed(service, http.MethodGet, d.Path, nil).Code != 503 {
		t.Fatal("expired last-known-good feed served")
	}
}

func TestProfileAndPlatformValidation(t *testing.T) {
	raw := rawConfig(t.TempDir(), profile("google", "cattees", "cattees"))
	raw.Feeds[0].VerifiedHost = "portal.example.test"
	data, _ := json.Marshal(raw)
	if _, err := parseConfig(data, "", t.TempDir(), fixtureStores); err == nil {
		t.Fatal("unverified merchant domain accepted")
	}
	raw.Feeds[0].VerifiedHost = "shop.example.test"
	raw.Feeds[0].Seller = "Ploos AS"
	data, _ = json.Marshal(raw)
	if _, err := parseConfig(data, "", t.TempDir(), fixtureStores); err == nil {
		t.Fatal("wrong seller accepted")
	}
	now := time.Now().UTC()
	p := productsFixture(t, now)[0]
	for _, tc := range []struct {
		name   string
		change func(*portal.Product)
		reason string
	}{
		{"preorder date", func(p *portal.Product) { p.Availability = "preorder" }, "availability_date"},
		{"apparel size", func(p *portal.Product) { p.Size = "" }, "incomplete_apparel"},
		{"identifiers", func(p *portal.Product) { p.IdentifierExists = "" }, "unverified_identifiers"},
		{"GTIN checksum", func(p *portal.Product) { p.GTIN = "1234567890123" }, "invalid_gtin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := loadFixtureConfig(t, rawConfig(t.TempDir(), profile("google", "cattees", "cattees")))
			row := p
			tc.change(&row)
			if _, reason := prepareItem(row, cfg.feeds[0], now, cfg.maxAge); reason != tc.reason {
				t.Fatalf("got %s, want %s", reason, tc.reason)
			}
		})
	}
}

type visitSource func(context.Context, []string, func(portal.Product) error) error

func (f visitSource) WalkProducts(ctx context.Context, stores []string, visit func(portal.Product) error) error {
	return f(ctx, stores, visit)
}

func TestPublicationKeepsReadableSnapshotWhileGenerating(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	cfg := loadFixtureConfig(t, rawConfig(t.TempDir(), profile("json", "cattees", "cattees")))
	products := productsFixture(t, now)[:2]
	service := Service{Config: cfg, Source: &fixtureSource{items: products}, now: func() time.Time { return now }}
	d := service.Definitions("all")[0]
	if _, err := service.Generate(t.Context(), d, false); err != nil {
		t.Fatal(err)
	}
	original := requestFeed(service, http.MethodGet, d.Path, nil).Body.String()

	ready, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	service.Source = visitSource(func(ctx context.Context, _ []string, visit func(portal.Product) error) error {
		p := products[0]
		p.Price = "501.00"
		if err := visit(p); err != nil {
			return err
		}
		close(ready)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	go func() { _, err := service.Generate(t.Context(), d, false); done <- err }()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("generation stopped before publication check: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("generation did not reach the publication check")
	}
	if current := requestFeed(service, http.MethodGet, d.Path, nil).Body.String(); current != original {
		t.Fatal("reader saw a partially generated replacement")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if current := requestFeed(service, http.MethodGet, d.Path, nil).Body.String(); !strings.Contains(current, "501.00") || !json.Valid([]byte(current)) {
		t.Fatal("reader did not see completed replacement")
	}
}

func TestPrivatePinterestSnapshotDownload(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	private := profile("pinterest", "cattees", "cattees")
	private.Public, private.Approved = false, false
	cfg := loadFixtureConfig(t, rawConfig(t.TempDir(), private))
	service := Service{Config: cfg, Source: &fixtureSource{items: productsFixture(t, now)}, now: func() time.Time { return now }}
	definition := service.Definitions("pinterest/cattees")[0]
	if _, err := service.Generate(t.Context(), definition, false); err != nil {
		t.Fatal(err)
	}
	var csvData strings.Builder
	if err := service.WriteSnapshot(definition, &csvData); err != nil {
		t.Fatal(err)
	}
	if count, err := ValidatePinterestCSV(strings.NewReader(csvData.String())); err != nil || count != 2 {
		t.Fatalf("private CSV: %d products; %v", count, err)
	}
	if response := requestFeed(service, http.MethodGet, definition.Path, nil); response.Code != 404 {
		t.Fatalf("private feed returned HTTP %d", response.Code)
	}
	now = now.Add(25 * time.Hour)
	if err := service.WriteSnapshot(definition, &csvData); err == nil {
		t.Fatal("download served an expired snapshot")
	}
}
