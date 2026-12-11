package admin

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/merchant"
	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
	"github.com/Ploos-AS/Ploos-Commerce/internal/readiness"
)

type merchantPage struct {
	Report                 readiness.Report
	Fields                 []input
	Stores                 []portal.Store
	Platform, Store, Brand string
	Preview                [][]string
	Message                string
	CSVCount               int
	Valid                  bool
}

func pinterestBrand(slug string) string {
	return "ADMIN_PINTEREST_BRAND_" + strings.ToUpper(slug)
}

func (a *Application) privatePinterest(slug string) (merchant.Service, merchant.Definition, error) {
	env := a.environment()
	store, ok := findStore(env, slug)
	if !ok {
		return merchant.Service{}, merchant.Definition{}, errors.New("select a store")
	}
	cfg, err := merchant.PrivatePinterest(a.privateDirectory(), a.auth.origin, store, env(pinterestBrand(slug)))
	if err != nil {
		return merchant.Service{}, merchant.Definition{}, err
	}
	service := merchant.Service{Config: cfg, Source: a.catalog}
	definitions := service.Definitions("pinterest/" + slug)
	if len(definitions) != 1 {
		return merchant.Service{}, merchant.Definition{}, errors.New("private Pinterest profile not available")
	}
	return service, definitions[0], nil
}

func (a *Application) merchantCenter(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(40 * time.Second))
	env := a.environment()
	stores, _ := portal.LoadStores(env)
	platform := r.URL.Query().Get("platform")
	if !readiness.ValidPlatform(platform) {
		platform = ""
	}
	slug := r.URL.Query().Get("store")
	data := merchantPage{Fields: displayFields(merchantFields, env), Stores: stores, Platform: platform, Store: slug,
		Brand: env(pinterestBrand(slug))}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	data.Report = (readiness.Inspector{Env: a.readinessEnv, Platform: platform}).Run(ctx)
	if slug != "" {
		service, definition, err := a.privatePinterest(slug)
		if err == nil {
			if file, err := service.ReadSnapshot(definition); err == nil {
				data.CSVCount, err = merchant.ValidatePinterestCSV(file)
				data.Valid = err == nil
				if err != nil {
					data.Message = err.Error()
				}
				_ = file.Close()
			}
			if file, err := service.ReadSnapshot(definition); err == nil {
				reader := csv.NewReader(file)
				for range 6 {
					row, err := reader.Read()
					if err != nil {
						break
					}
					data.Preview = append(data.Preview, row)
				}
				_ = file.Close()
			}
			if len(data.Preview) == 0 {
				data.Message = "No current private CSV for this profile."
			}
		} else {
			data.Message = err.Error()
		}
	}
	a.render(w, r, "merchant", "Merchant Center", data)
}

func (a *Application) generatePinterest(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(40 * time.Second))
	slug := r.PostForm.Get("store")
	brand := strings.TrimSpace(r.PostForm.Get("brand"))
	env := a.environment()
	store, ok := findStore(env, slug)
	if !ok || len(brand) > 70 || brand == "" {
		http.Error(w, "Choose a store and enter its verified product brand", http.StatusBadRequest)
		return
	}
	if _, err := merchant.PrivatePinterest(a.privateDirectory(), a.auth.origin, store, brand); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := a.saveSettings(r.Context(), map[string]string{pinterestBrand(slug): brand}, "merchant_settings_changed", slug); err != nil {
		serverError(w)
		return
	}
	service, definition, err := a.privatePinterest(slug)
	if err != nil {
		serverError(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	report, err := service.Generate(ctx, definition, false)
	if err != nil {
		if report.Scanned > 0 {
			a.render(w, r, "export-result", "Private Pinterest CSV", report)
		} else {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
		return
	}
	if err := auditEvent(r.Context(), a.state, "private_pinterest_generated", slug); err != nil {
		serverError(w)
		return
	}
	http.Redirect(w, r, "/admin/merchant?platform=pinterest&store="+url.QueryEscape(slug), http.StatusSeeOther)
}

func (a *Application) downloadPinterest(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(40 * time.Second))
	slug := r.URL.Query().Get("store")
	service, definition, err := a.privatePinterest(slug)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	file, err := service.ReadSnapshot(definition)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="pinterest-`+slug+`.csv"`)
	_, _ = io.Copy(w, file)
}
