package admin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/buildinfo"
	"github.com/Ploos-AS/Ploos-Commerce/internal/feeds"
	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

func serverError(w http.ResponseWriter) {
	http.Error(w, "Administration data unavailable", http.StatusServiceUnavailable)
}

func (a *Application) setupRoutes() {
	mux := http.NewServeMux()
	a.routes = mux
	mux.HandleFunc("GET /admin", a.dashboard)
	mux.HandleFunc("GET /admin/{$}", a.dashboard)
	mux.HandleFunc("POST /admin/logout", func(w http.ResponseWriter, r *http.Request) {
		a.auth.logout(w, r)
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
	})
	mux.HandleFunc("GET /admin/stores", a.stores)
	mux.HandleFunc("GET /admin/stores/{store}", a.editStore)
	mux.HandleFunc("POST /admin/stores/{store}", a.saveStore)
	mux.HandleFunc("GET /admin/imports", a.imports)
	mux.HandleFunc("POST /admin/imports/validate", a.validateRemote)
	mux.HandleFunc("POST /admin/imports/{id}/approve", a.approveImport)
	mux.HandleFunc("POST /admin/imports/{id}/cancel", a.cancelImport)
	mux.HandleFunc("GET /admin/products", a.products)
	mux.HandleFunc("GET /admin/products/source", a.productSource)
	mux.HandleFunc("POST /admin/products/override", a.overrideProduct)
	mux.HandleFunc("GET /admin/collections", a.collections)
	mux.HandleFunc("POST /admin/collections", a.saveCollection)
	mux.HandleFunc("GET /admin/merchant", a.merchantCenter)
	mux.HandleFunc("POST /admin/merchant/generate", a.generatePinterest)
	mux.HandleFunc("GET /admin/merchant/download", a.downloadPinterest)
	mux.HandleFunc("GET /admin/system", a.system)
	mux.HandleFunc("POST /admin/system/integrity", a.integrity)
	mux.HandleFunc("GET /admin/audit", a.audit)
	a.settingsRoute(mux, "business", "Business", businessFields, "business_changed")
	a.settingsRoute(mux, "settings", "Settings", settingsFields, "settings_changed")
	mux.HandleFunc("POST /admin/merchant/settings", a.settingsHandler(merchantFields, "merchant_settings_changed", "/admin/merchant"))
}

type storeRow struct {
	portal.Store
	Variants, Groups int
	Imported         time.Time
	Failed, Stale    bool
}

type dashboardPage struct {
	Stores                               []storeRow
	Configured, Active, Groups, Variants int
	Failed, Stale, Missing, ReadyStores  int
	Last                                 time.Time
	System                               systemPage
}

func (a *Application) storeRows(ctx context.Context) ([]storeRow, error) {
	summaries, err := a.catalog.Summaries(ctx)
	if err != nil {
		return nil, err
	}
	reports, err := a.catalog.Reports(ctx)
	if err != nil {
		return nil, err
	}
	counts, failures := map[string]portal.CatalogSummary{}, map[string]bool{}
	for _, summary := range summaries {
		counts[summary.StoreSlug] = summary
	}
	for _, report := range reports {
		failures[report.Store] = report.Outcome == "failed"
	}
	env := a.environment()
	age, _ := portal.CatalogMaxAge(env)
	var result []storeRow
	for _, entry := range portal.InspectStores(env) {
		count := counts[entry.Slug]
		result = append(result, storeRow{Store: entry.Store, Variants: count.Count, Groups: count.GroupCount, Imported: count.ImportedAt,
			Failed: failures[entry.Slug], Stale: count.Count > 0 && time.Since(count.ImportedAt) >= age})
	}
	return result, nil
}

func (a *Application) dashboard(w http.ResponseWriter, r *http.Request) {
	rows, err := a.storeRows(r.Context())
	if err != nil {
		serverError(w)
		return
	}
	data := dashboardPage{Stores: rows, System: a.systemInfo(r.Context())}
	for _, store := range rows {
		data.Groups += store.Groups
		data.Variants += store.Variants
		if store.FeedURL != "" {
			data.Configured++
		}
		if store.Enabled {
			data.Active++
			if store.ShopURL == "" || store.Seller == "" || store.TermsURL == "" || store.VerificationReference == "" {
				data.Missing++
			} else if store.Variants > 0 && !store.Stale {
				data.ReadyStores++
			}
		}
		if store.Failed {
			data.Failed++
		}
		if store.Stale {
			data.Stale++
		}
		if store.Imported.After(data.Last) {
			data.Last = store.Imported
		}
	}
	a.render(w, r, "dashboard", "Dashboard", data)
}

func (a *Application) stores(w http.ResponseWriter, r *http.Request) {
	rows, err := a.storeRows(r.Context())
	if err != nil {
		serverError(w)
		return
	}
	a.render(w, r, "stores", "Stores", rows)
}

type storeEditor struct {
	Store  portal.Store
	Fields []input
}

func (a *Application) editStore(w http.ResponseWriter, r *http.Request) {
	env := a.environment()
	store, ok := findStore(env, r.PathValue("store"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	values := storeInputValues(store, env)
	a.render(w, r, "store", store.Name, storeEditor{store, displayFields(storeFields, func(key string) string { return values[key] })})
}

func (a *Application) saveStore(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("store")
	env := a.environment()
	store, ok := findStore(env, slug)
	if !ok {
		http.NotFound(w, r)
		return
	}
	p := prefix(slug)
	updates, err := getFields(r, storeFields, p)
	if err == nil {
		_, err = strconv.ParseBool(updates[p+"ENABLED"])
		if err != nil {
			err = errors.New("enabled must be true or false")
		}
	}
	if err == nil && !feeds.ValidSourceHost(updates[p+"BRAND_DOMAIN"]) {
		err = errors.New("enter a lowercase brand DNS hostname")
	}
	if err == nil {
		_, err = exactHosts(updates[p+"SOURCE_HOSTS"])
	}
	if err == nil {
		candidate := store
		candidate.FeedURL = updates[p+"FEED_URL"]
		_, err = a.fetcher(envWith(env, updates), candidate, candidate.FeedURL != "")
	}
	if err == nil && store.VerificationReference != "" && store.VerificationReference == updates[p+"VERIFICATION_REFERENCE"] {
		for _, field := range []string{"URL", "SELLER", "TERMS_URL", "SHIPPING_URL", "RETURNS_URL", "SUPPORT_URL", "MARKET", "LANGUAGE", "CURRENCY"} {
			if updates[p+field] != env(p+field) {
				err = errors.New("update the operator confirmation reference for the changed storefront details or clear it to keep purchase links disabled")
				break
			}
		}
	}
	if err == nil {
		err = a.saveSettings(r.Context(), updates, "store_changed", slug)
	}
	if err != nil {
		a.renderPage(w, http.StatusBadRequest, page{Title: store.Name, Section: "store", Message: err.Error(), CSRF: r.PostForm.Get("csrf"),
			Data: storeEditor{store, displayFields(storeFields, func(key string) string { return r.PostForm.Get(key) })}})
		return
	}
	http.Redirect(w, r, "/admin/stores/"+slug, http.StatusSeeOther)
}

type importsPage struct {
	Stores []portal.Store
	Jobs   []job
	Store  string
}

func (a *Application) imports(w http.ResponseWriter, r *http.Request) {
	stores, err := portal.LoadStores(a.environment())
	if err != nil {
		serverError(w)
		return
	}
	rows, err := a.state.QueryContext(r.Context(), "SELECT "+jobColumns+" FROM job ORDER BY created DESC,id DESC LIMIT 50")
	if err != nil {
		serverError(w)
		return
	}
	defer rows.Close()
	data := importsPage{Stores: stores, Store: r.URL.Query().Get("store")}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			serverError(w)
			return
		}
		data.Jobs = append(data.Jobs, j)
	}
	if rows.Err() != nil {
		serverError(w)
		return
	}
	a.render(w, r, "imports", "Imports", data)
}

func (a *Application) validateRemote(w http.ResponseWriter, r *http.Request) {
	if err := a.enqueue(r.Context(), r.PostForm.Get("store"), "remote", nil); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/admin/imports", http.StatusSeeOther)
}

func (a *Application) approveImport(w http.ResponseWriter, r *http.Request) {
	if err := a.approve(r.Context(), r.PathValue("id"), r.PostForm.Get("sha256")); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	http.Redirect(w, r, "/admin/imports", http.StatusSeeOther)
}

func (a *Application) cancelImport(w http.ResponseWriter, r *http.Request) {
	if err := a.cancelJob(r.Context(), r.PathValue("id")); err != nil {
		http.Error(w, "Job is unavailable or has already started.", http.StatusConflict)
		return
	}
	http.Redirect(w, r, "/admin/imports", http.StatusSeeOther)
}

type productsPage struct {
	Items          []portal.CatalogItem
	Stores         []portal.StoreConfiguration
	Filter         portal.BrowseQuery
	Next, Previous string
}

func (a *Application) products(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	n, _ := strconv.Atoi(query.Get("page"))
	if n < 1 || n > 10000 {
		n = 1
	}
	filter := portal.BrowseQuery{Admin: true, Limit: 31, Offset: (n - 1) * 30,
		Store: query.Get("store"), Search: strings.TrimSpace(query.Get("q")),
		Category: query.Get("category"), Group: query.Get("group"), Currency: query.Get("currency"),
		Availability: query.Get("availability"), Visibility: query.Get("visibility"), Featured: query.Get("featured")}
	if len(filter.Search) > 160 || len(filter.Category) > 512 || len(filter.Group) > 512 {
		http.Error(w, "Product filter is too long", http.StatusBadRequest)
		return
	}
	items, err := a.catalog.Browse(r.Context(), filter)
	if err != nil {
		serverError(w)
		return
	}
	data := productsPage{Items: items, Filter: filter, Stores: portal.InspectStores(a.environment())}
	pageURL := func(value int) string {
		query.Set("page", strconv.Itoa(value))
		return "/admin/products?" + query.Encode()
	}
	if n > 1 {
		data.Previous = pageURL(n - 1)
	}
	if len(items) > 30 {
		data.Items, data.Next = items[:30], pageURL(n+1)
	}
	a.render(w, r, "products", "Products", data)
}

func (a *Application) productSource(w http.ResponseWriter, r *http.Request) {
	key, err := parseKey(r.URL.Query().Get("key"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 || offset > 100000 {
		offset = 0
	}
	data, err := a.catalog.AdminDetail(r.Context(), key, "", 30, offset)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	view := struct {
		portal.ProductPage
		Next, Previous string
	}{ProductPage: data}
	pageURL := func(offset int) string {
		return "/admin/products/source?" + url.Values{"key": {keyString(key)}, "offset": {strconv.Itoa(offset)}}.Encode()
	}
	if data.More {
		view.Next = pageURL(offset + 30)
	}
	if offset > 0 {
		view.Previous = pageURL(max(0, offset-30))
	}
	a.render(w, r, "source", "Imported product data", view)
}

func (a *Application) overrideProduct(w http.ResponseWriter, r *http.Request) {
	key, err := parseKey(r.PostForm.Get("key"))
	position, bad := strconv.Atoi(r.PostForm.Get("position"))
	if err != nil || bad != nil || position < 0 || position > 1000 {
		http.Error(w, "Invalid product or featured position", http.StatusBadRequest)
		return
	}
	hidden := r.PostForm.Get("hidden") == "on"
	if err := a.catalog.SetOverride(r.Context(), key, hidden, position); err != nil {
		serverError(w)
		return
	}
	subject := key.Store
	err = withState(r.Context(), a.state, func(tx *sql.Tx) error {
		if err := auditEvent(r.Context(), tx, "product_visibility_changed", subject); err != nil {
			return err
		}
		return auditEvent(r.Context(), tx, "featured_position_changed", subject)
	})
	if err != nil {
		http.Error(w, "Product was updated, but the audit event could not be recorded", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, "/admin/products?store="+url.QueryEscape(key.Store)+"&group="+url.QueryEscape(key.ID), http.StatusSeeOther)
}

func (a *Application) settingsRoute(mux *http.ServeMux, section, title string, fields []field, event string) {
	path := "/admin/" + section
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		env := a.environment()
		settings, _ := portal.LoadSiteSettings(env)
		defaults := map[string]string{
			"PORTAL_LEGAL_NAME": settings.LegalName, "PORTAL_TRADING_NAME": settings.TradingName,
			"PORTAL_ORGANIZATION_NUMBER": settings.Number, "PORTAL_REGISTERED_ADDRESS": settings.Address,
			"PORTAL_COMPANY_WEBSITE": settings.CompanyWebsite, "PORTAL_COUNTRY": settings.Country,
		}
		a.render(w, r, section, title, displayFields(fields, func(key string) string {
			if v := env(key); v != "" {
				return v
			}
			return defaults[key]
		}))
	})
	mux.HandleFunc("POST "+path, a.settingsHandler(fields, event, path))
}

func (a *Application) settingsHandler(fields []field, event, redirect string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		updates, err := getFields(r, fields, "")
		if err == nil {
			err = a.saveSettings(r.Context(), updates, event, "")
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, redirect, http.StatusSeeOther)
	}
}

type systemPage struct {
	Version, Revision, Uptime, Health, Integrity string
	CatalogBytes, AdminBytes                     int64
	CatalogSchema, AdminSchema                   int
	Last                                         time.Time
	CPU, Memory, PIDs                            string
}

func fileSize(path string) int64 {
	var size int64
	for _, name := range []string{path, path + "-wal"} {
		if info, err := os.Stat(name); err == nil {
			size += info.Size()
		}
	}
	return size
}

func cgroupLimit(filename string) string {
	file, err := os.ReadFile("/sys/fs/cgroup/" + filename)
	if err != nil {
		return "Unavailable"
	}
	return strings.TrimSpace(string(file))
}

func (a *Application) systemInfo(ctx context.Context) systemPage {
	data := systemPage{Version: buildinfo.Version, Revision: a.revision, Uptime: time.Since(a.started).Round(time.Second).String(),
		Health: "Catalog unavailable", CatalogBytes: fileSize(a.options.DBPath), AdminBytes: fileSize(a.root + "/admin.sqlite3"),
		CPU: cgroupLimit("cpu.max"), Memory: cgroupLimit("memory.max"), PIDs: cgroupLimit("pids.max")}
	data.CatalogSchema, _ = a.catalog.SchemaVersion(ctx)
	_ = a.state.QueryRowContext(ctx, "PRAGMA user_version").Scan(&data.AdminSchema)
	if rows, err := a.catalog.Summaries(ctx); err == nil {
		data.Health = "Catalog readable"
		for _, row := range rows {
			if row.ImportedAt.After(data.Last) {
				data.Last = row.ImportedAt
			}
		}
	}
	return data
}

func (a *Application) system(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, "system", "System", a.systemInfo(r.Context()))
}

func (a *Application) integrity(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	info := a.systemInfo(ctx)
	info.Integrity = "Catalog and admin databases passed SQLite integrity checks"
	var adminResult string
	if a.catalog.CheckIntegrity(ctx) != nil || a.state.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&adminResult) != nil || adminResult != "ok" {
		info.Integrity = "An integrity check failed or timed out"
	}
	a.render(w, r, "system", "System", info)
}

type auditRow struct{ At, Actor, Event, Subject string }

func (a *Application) audit(w http.ResponseWriter, r *http.Request) {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	if before <= 0 {
		before = 1<<63 - 1
	}
	rows, err := a.state.QueryContext(r.Context(), "SELECT id,at,actor,event,subject FROM audit WHERE id<? ORDER BY id DESC LIMIT 101", before)
	if err != nil {
		serverError(w)
		return
	}
	defer rows.Close()
	var data struct {
		Rows []auditRow
		Next string
	}
	var last int64
	for rows.Next() {
		var row auditRow
		var id int64
		if err := rows.Scan(&id, &row.At, &row.Actor, &row.Event, &row.Subject); err != nil {
			serverError(w)
			return
		}
		if len(data.Rows) == 100 {
			data.Next = fmt.Sprintf("/admin/audit?before=%d", last)
			break
		}
		data.Rows = append(data.Rows, row)
		last = id
	}
	a.render(w, r, "audit", "Audit Log", data)
}
