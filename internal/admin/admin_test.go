package admin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/adminauth"
	"github.com/Ploos-AS/Ploos-Commerce/internal/feeds"
	"github.com/Ploos-AS/Ploos-Commerce/internal/merchant"
	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

const fixture = "../merchant/testdata/catalog.xml"
const password = "an intentionally long test password"

type adminClient struct {
	app     *Application
	cookies map[string]*http.Cookie
	csrf    string
}

func (c *adminClient) request(method, path, contentType string, body io.Reader) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://commerce.ploos.no"+path, body)
	r.Header.Set("Origin", "https://commerce.ploos.no")
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	for _, cookie := range c.cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	c.app.ServeHTTP(w, r)
	for _, cookie := range w.Result().Cookies() {
		if cookie.MaxAge < 0 {
			delete(c.cookies, cookie.Name)
		} else {
			c.cookies[cookie.Name] = cookie
		}
	}
	return w
}

func (c *adminClient) post(path string, values url.Values) *httptest.ResponseRecorder {
	if values == nil {
		values = url.Values{}
	}
	values.Set("csrf", c.csrf)
	return c.request("POST", path, "application/x-www-form-urlencoded", strings.NewReader(values.Encode()))
}

func expect(t *testing.T, w *httptest.ResponseRecorder, status int, substrings ...string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status %d wanted %d: %s", w.Code, status, w.Body.String())
	}
	for _, substring := range substrings {
		if !strings.Contains(w.Body.String(), substring) {
			t.Fatalf("missing %q in %s", substring, w.Body.String())
		}
	}
}

func adminTestEnvironment(t *testing.T) (map[string]string, *feeds.Database, PublicFactory) {
	t.Helper()
	dir := t.TempDir()
	credential := filepath.Join(dir, "credential")
	hash, err := adminauth.Hash([]byte(password))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(credential, []byte(hash), 0600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"COMMERCE_CATALOG_DB": filepath.Join(dir, "catalog.sqlite3"), "COMMERCE_ADMIN_PASSWORD_FILE": credential,
		"STORE_CATTEES_FEED_URL": "https://cattees.myspreadshop.no/products.rss", "FEED_TRUSTED_HOSTS": "cattees.myspreadshop.no",
	}
	db, err := feeds.Open(t.Context(), env["COMMERCE_CATALOG_DB"])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return env, db, func(env func(string) string, catalog portal.ProductCatalog) (http.Handler, error) {
		return portal.NewWithProductCatalog(env, os.DirFS("../../assets"), catalog)
	}
}

func openTestAdmin(t *testing.T, env map[string]string, db *feeds.Database, factory PublicFactory) *Application {
	t.Helper()
	app, err := Open(t.Context(), func(key string) string { return env[key] }, db, factory, "test-revision")
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func loginTest(t *testing.T, client *adminClient) {
	t.Helper()
	expect(t, client.request("GET", "/admin/login", "", nil), 200, "Sign in")
	client.csrf = client.cookies[csrfCookie].Value
	expect(t, client.post("/admin/login", url.Values{"password": {password}}), 303)
	cookie := client.cookies[sessionCookie]
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Domain != "" {
		t.Fatalf("session cookie flags are incorrect: %+v", cookie)
	}
	session := client.app.auth.sessions[sha256.Sum256([]byte(cookie.Value))]
	client.csrf = session.csrf
}

func TestAuthentication(t *testing.T) {
	env, db, factory := adminTestEnvironment(t)
	if disabled, err := Open(t.Context(), func(string) string { return "" }, nil, factory, ""); err != nil || disabled != nil {
		t.Fatal("admin must remain disabled without provisioning", err)
	}
	app := openTestAdmin(t, env, db, factory)
	defer app.Close()
	client := &adminClient{app: app, cookies: map[string]*http.Cookie{}}
	expect(t, client.request("GET", "/admin/products", "", nil), 303)
	expect(t, client.post("/admin/products/override", nil), 401)
	expect(t, client.post("/admin/login", url.Values{"password": {password}}), 403)
	expect(t, client.request("GET", "/admin/login", "", nil), 200)
	for range 5 {
		client.csrf = client.cookies[csrfCookie].Value
		expect(t, client.post("/admin/login", url.Values{"password": {"bad"}}), 401)
	}
	client.csrf = client.cookies[csrfCookie].Value
	expect(t, client.post("/admin/login", url.Values{"password": {password}}), 429)
	app.auth.lastTry = time.Now().Add(-2 * time.Minute)
	loginTest(t, client)
	correct := client.csrf
	client.csrf = "invalid"
	expect(t, client.post("/admin/logout", nil), 403)
	client.csrf = correct
	r := httptest.NewRequest("POST", "https://commerce.ploos.no/admin/logout", nil)
	r.Header.Set("Origin", "https://other.example")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	expect(t, w, 403)
	expect(t, client.post("/admin/logout", nil), 303)
	expect(t, client.request("GET", "/admin", "", nil), 303)
	loginTest(t, client)
	key := sha256.Sum256([]byte(client.cookies[sessionCookie].Value))
	app.auth.sessions[key] = session{expires: time.Now().Add(-time.Second)}
	expect(t, client.request("GET", "/admin", "", nil), 303)
}

func storeForm(a *Application, slug string) url.Values {
	env := a.environment()
	store, _ := findStore(env, slug)
	form := url.Values{}
	for field, value := range storeInputValues(store, env) {
		form.Set(field, value)
	}
	return form
}

func waitJob(t *testing.T, a *Application, slug, state string) job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		job, err := scanJob(a.state.QueryRowContext(t.Context(), "SELECT "+jobColumns+" FROM job WHERE store=? ORDER BY created DESC,changed DESC LIMIT 1", slug))
		if err == nil && job.State == state {
			return job
		}
		if err == nil && job.State == "Failed" && state != "Failed" {
			t.Fatalf("job failed: %+v", job)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("store %s did not reach %s", slug, state)
	return job{}
}

func uploadFixture(t *testing.T, c *adminClient, slug string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	_ = writer.WriteField("csrf", c.csrf)
	_ = writer.WriteField("store", slug)
	file, err := writer.CreateFormFile("feed", "fixture.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = file.Write(data)
	_ = writer.Close()
	return c.request("POST", "/admin/imports/upload", writer.FormDataContentType(), &buffer)
}

func finishImport(t *testing.T, a *Application, c *adminClient, slug string) job {
	t.Helper()
	validated := waitJob(t, a, slug, "Awaiting approval")
	expect(t, c.post("/admin/imports/"+validated.ID+"/approve", url.Values{"sha256": {"different"}}), 409)
	expect(t, c.post("/admin/imports/"+validated.ID+"/approve", url.Values{"sha256": {validated.Checksum}}), 303)
	finished := waitJob(t, a, slug, "Completed")
	if finished.Result.Count != 2 || finished.Checksum != validated.Checksum {
		t.Fatalf("approved snapshot was not retained: %+v", finished)
	}
	return finished
}

func TestStoreOnboardingAndCatalogControls(t *testing.T) {
	env, db, factory := adminTestEnvironment(t)
	fetcher, _ := feeds.NewFetcher(nil, time.Second, 1<<20, 100)
	if _, err := (feeds.Engine{DB: db, Fetcher: fetcher}).RunFile(t.Context(), portal.Store{Slug: "cattees"}, fixture, false); err != nil {
		t.Fatal(err)
	}
	app := openTestAdmin(t, env, db, factory)
	closed := false
	defer func() {
		if !closed {
			app.Close()
		}
	}()
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	app.download = func(_ context.Context, _ *feeds.Fetcher, store portal.Store, w io.Writer) (feeds.SourceMetadata, error) {
		_, err := w.Write(data)
		return feeds.SourceMetadata{Host: "shop.example.test", Age: "360"}, err
	}
	client := &adminClient{app: app, cookies: map[string]*http.Cookie{}}
	loginTest(t, client)
	for _, route := range []string{"/admin", "/admin/stores", "/admin/products", "/admin/collections", "/admin/imports",
		"/admin/merchant", "/admin/business", "/admin/settings", "/admin/system", "/admin/audit"} {
		expect(t, client.request("GET", route, "", nil), 200)
	}
	expect(t, client.request("GET", "/admin/stores", "", nil), 200, "CatTees", "DogTees")
	expect(t, client.request("GET", "/admin/stores/aiexhibition", "", nil), 404)
	listings := storeForm(app, "dogtees")
	listings.Set("NAME", "DogTees Studio")
	listings.Set("PUBLIC_SLUG", "dogtees-studio")
	listings.Set("FEED_URL", "https://shop.example.test/products.rss")
	expect(t, client.post("/admin/stores/dogtees", listings), 400, "allowlist")
	listings.Set("SOURCE_HOSTS", "shop.example.test")
	expect(t, client.post("/admin/stores/dogtees", listings), 303)
	expect(t, client.request("GET", "/stores/dogtees-studio", "", nil), 200, "DogTees Studio")
	expect(t, client.request("GET", "/stores/dogtees", "", nil), 301)
	expect(t, client.post("/admin/imports/validate", url.Values{"store": {"dogtees"}}), 303)
	waitJob(t, app, "dogtees", "Awaiting approval")
	expect(t, client.post("/admin/imports/validate", url.Values{"store": {"dogtees"}}), 400, "already open")
	finishImport(t, app, client, "dogtees")
	expect(t, client.request("GET", "/stores/dogtees-studio/products", "", nil), 200, "NOK")
	expect(t, client.request("GET", "/admin/products?store=dogtees&q=katt", "", nil), 200, "249.90 NOK")
	products, err := db.List(t.Context(), "dogtees", 1, 0)
	if err != nil || len(products) != 1 {
		t.Fatalf("list products: %v; %v", products, err)
	}
	path := portal.ProductVariantPath(products[0])
	expect(t, client.request("GET", path, "", nil), 200, "purchase link for this listing is unavailable")
	listings = storeForm(app, "dogtees")
	listings.Set("URL", "https://shop.example.test/cats")
	listings.Set("SELLER", "Fixture seller")
	listings.Set("TERMS_URL", "https://shop.example.test/terms")
	for field, value := range map[string]string{"MARKET": "NO", "LANGUAGE": "nb", "CURRENCY": "NOK"} {
		listings.Set(field, value)
	}
	expect(t, client.post("/admin/stores/dogtees", listings), 303)
	expect(t, client.request("GET", path, "", nil), 200, "purchase link for this listing is unavailable")
	listings.Set("VERIFICATION_REFERENCE", "operator review 2026-12-11")
	expect(t, client.post("/admin/stores/dogtees", listings), 303)
	expect(t, client.request("GET", path, "", nil), 200, "Sold by Fixture seller")
	expect(t, client.post("/admin/merchant/generate", url.Values{"store": {"dogtees"}, "brand": {"Fixture brand"}}), 303)
	csv := client.request("GET", "/admin/merchant/download?store=dogtees", "", nil)
	expect(t, csv, 200)
	if count, err := merchant.ValidatePinterestCSV(csv.Body); err != nil || count != 2 {
		t.Fatalf("private csv: count %d err %v", count, err)
	}
	expect(t, client.request("GET", "/feeds/pinterest/dogtees.csv", "", nil), 404)
	expect(t, client.request("GET", "/admin/merchant?platform=pinterest&store=dogtees", "", nil), 200, "platform_eligibility", "2 rows passed")
	key := keyString(products[0].GroupKey())
	expect(t, client.post("/admin/products/override", url.Values{"key": {key}, "hidden": {"on"}, "position": {"1"}}), 303)
	expect(t, client.request("GET", path, "", nil), 404)
	expect(t, client.request("GET", "/admin/products?store=dogtees&visibility=hidden", "", nil), 200, "249.90 NOK")
	expect(t, client.post("/admin/collections", url.Values{"slug": {"test-collection"}, "name": {"Our test collection"}, "products": {path}}), 303)
	expect(t, client.request("GET", "/collections/test-collection", "", nil), 404)
	expect(t, client.post("/admin/collections", url.Values{"original": {"test-collection"}, "slug": {"test-collection"},
		"name": {"Our test collection"}, "products": {path}, "published": {"on"}}), 303)
	expect(t, client.request("GET", "/collections/test-collection", "", nil), 200, "No products are currently available")
	if _, err := (feeds.Engine{DB: db, Fetcher: fetcher}).RunFile(t.Context(), portal.Store{Slug: "dogtees"}, fixture, false); err != nil {
		t.Fatal(err)
	}
	expect(t, client.request("GET", path, "", nil), 404)
	expect(t, client.post("/admin/products/override", url.Values{"key": {key}, "position": {"1"}}), 303)
	expect(t, client.request("GET", "/collections/test-collection", "", nil), 200, key)
	expect(t, client.request("GET", "/", "", nil), 200, "Featured products", key)
	expect(t, client.request("GET", "/admin/audit", "", nil), 200, "import_approved", "product_visibility_changed", "collection_changed")
	expect(t, uploadFixture(t, client, "freshteez", []byte("<rss><channel/></rss>")), 303)
	waitJob(t, app, "freshteez", "Failed")
	if summaries, err := db.Summaries(t.Context()); err != nil || len(summaries) != 2 || summaries[0].StoreSlug != "cattees" || summaries[0].Count != 2 {
		t.Fatalf("baseline damaged: %v %v", summaries, err)
	}
	app.Close()
	closed = true
	restarted := openTestAdmin(t, env, db, factory)
	defer restarted.Close()
	anonymous := &adminClient{app: restarted, cookies: map[string]*http.Cookie{}}
	expect(t, anonymous.request("GET", "/stores/dogtees-studio", "", nil), 200, "DogTees Studio")
	expect(t, anonymous.request("GET", "/collections/test-collection", "", nil), 200, key)
	expect(t, anonymous.request("GET", "/admin", "", nil), 303)
	version, err := db.SchemaVersion(t.Context())
	if err != nil || version != 2 {
		t.Fatalf("incompatible catalog schema: %d %v", version, err)
	}
}

func TestStoreSnapshotTamperingAndRecovery(t *testing.T) {
	env, db, factory := adminTestEnvironment(t)
	app := openTestAdmin(t, env, db, factory)
	defer app.Close()
	client := &adminClient{app: app, cookies: map[string]*http.Cookie{}}
	loginTest(t, client)
	data, _ := os.ReadFile(fixture)
	expect(t, uploadFixture(t, client, "divesite", data), 303)
	j := waitJob(t, app, "divesite", "Awaiting approval")
	if err := os.WriteFile(app.snapshot(j.ID), []byte("altered"), 0600); err != nil {
		t.Fatal(err)
	}
	expect(t, client.post("/admin/imports/"+j.ID+"/approve", url.Values{"sha256": {j.Checksum}}), 303)
	j = waitJob(t, app, "divesite", "Failed")
	if !strings.Contains(j.Message, "checksum changed") {
		t.Fatalf("unexpected job status %+v", j)
	}
	_, err := db.AdminDetail(t.Context(), portal.ProductKey{Store: "divesite", ID: "tee", Grouped: true}, "", 1, 0)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("tampered snapshot reached SQLite: %v", err)
	}
}

func TestRestartMarksClaimedJobsInterrupted(t *testing.T) {
	env, db, factory := adminTestEnvironment(t)
	app := openTestAdmin(t, env, db, factory)
	ctx := t.Context()
	if _, err := app.state.ExecContext(ctx, `INSERT INTO job(id,store,source,state,created,changed,revision)
		VALUES('fixture-claimed','cattees','upload','Importing',1,1,'fixture')`); err != nil {
		t.Fatal(err)
	}
	app.Close()
	restarted := openTestAdmin(t, env, db, factory)
	defer restarted.Close()
	job := waitJob(t, restarted, "cattees", "Interrupted")
	if !strings.Contains(job.Message, "restarted") {
		t.Fatalf("missing recovery advice: %+v", job)
	}
	if rows, err := db.Summaries(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("interrupted import was unexpectedly rerun: %v %v", rows, err)
	}
	var version int
	if err := restarted.state.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 1 {
		t.Fatalf("reopened admin schema version %d: %v", version, err)
	}
}
