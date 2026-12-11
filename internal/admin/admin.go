package admin

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"database/sql"
	"embed"
	"errors"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/adminauth"
	"github.com/Ploos-AS/Ploos-Commerce/internal/feeds"
	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
	"golang.org/x/sys/unix"
)

//go:embed pages.html admin.css
var resources embed.FS

type PublicFactory func(func(string) string, portal.ProductCatalog) (http.Handler, error)

type appliedConfig struct {
	values map[string]string
	public http.Handler
}

type Application struct {
	base       func(string) string
	catalog    *feeds.Database
	state      *sql.DB
	factory    PublicFactory
	config     atomic.Pointer[appliedConfig]
	change     sync.Mutex
	options    feeds.Options
	auth       authentication
	pages      *template.Template
	routes     *http.ServeMux
	root       string
	revision   string
	started    time.Time
	cancel     context.CancelFunc
	workerDone chan struct{}
	instance   *os.File
	wake       chan struct{}
	download   func(context.Context, *feeds.Fetcher, portal.Store, io.Writer) (feeds.SourceMetadata, error)
}

func Open(ctx context.Context, env func(string) string, catalog *feeds.Database, factory PublicFactory, revision string) (*Application, error) {
	path := env("COMMERCE_ADMIN_PASSWORD_FILE")
	if path == "" {
		return nil, nil
	}
	if catalog == nil || env("COMMERCE_CATALOG_DB") == "" {
		return nil, errors.New("Commerce Admin requires COMMERCE_CATALOG_DB on persistent storage")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot read Commerce Admin credential file")
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0037 != 0 {
		file.Close()
		return nil, errors.New("Commerce Admin credential file must be regular and private (0400 or 0440)")
	}
	value, err := io.ReadAll(io.LimitReader(file, 257))
	file.Close()
	if err != nil || len(value) > 256 {
		return nil, errors.New("invalid Commerce Admin credential file")
	}
	credential, err := adminauth.Parse(string(value))
	clear(value)
	if err != nil {
		return nil, err
	}
	site, err := portal.LoadSiteSettings(env)
	if err != nil {
		return nil, err
	}
	options, err := feeds.LoadOptions(env)
	if err != nil {
		return nil, err
	}
	// Bound the web workflow independently of optional legacy CLI limits.
	options.MaxBytes = min(options.MaxBytes, 32<<20)
	options.Timeout = min(options.Timeout, 60*time.Second)
	root := options.DBPath + ".admin"
	if err := os.Mkdir(root, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("Commerce Admin state directory must be private (0700)")
	}
	instance, err := os.OpenFile(filepath.Join(root, "instance.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(instance.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		instance.Close()
		return nil, errors.New("Commerce Admin is already running on this catalog")
	}
	a := &Application{
		base: env, catalog: catalog, factory: factory, options: options, root: root,
		started: time.Now(), revision: revision, instance: instance, wake: make(chan struct{}, 1),
		auth: authentication{credential: credential, origin: site.Origin, key: make([]byte, 32), sessions: map[[32]byte]session{}},
	}
	_, _ = rand.Read(a.auth.key)
	if err := a.initialize(ctx); err != nil {
		a.Close()
		return nil, err
	}
	return a, nil
}

func (a *Application) initialize(ctx context.Context) error {
	var err error
	a.state, err = openState(ctx, filepath.Join(a.root, "admin.sqlite3"))
	if err != nil {
		return err
	}
	values, err := a.loadSettings(ctx)
	if err != nil {
		return err
	}
	config, err := a.buildConfig(values)
	if err != nil {
		return err
	}
	a.config.Store(config)
	a.pages, err = template.New("pages.html").Funcs(template.FuncMap{
		"productURL": portal.ProductVariantPath, "key": keyString,
	}).ParseFS(resources, "pages.html")
	if err != nil {
		return err
	}
	// Pending validations can resume; a job interrupted after a write started
	// requires operator inspection of the catalog and latest attempt.
	if _, err := a.state.ExecContext(ctx, `UPDATE job SET state='Interrupted', changed=?, message='Process restarted. Check the last catalog attempt before retrying.'
		WHERE state IN ('Validating','Importing','Queued import')`, time.Now().Unix()); err != nil {
		return err
	}
	a.setupRoutes()
	ctx, a.cancel = context.WithCancel(ctx)
	a.workerDone = make(chan struct{})
	go a.work(ctx)
	a.notify()
	return nil
}

func (a *Application) Close() {
	if a.cancel != nil {
		a.cancel()
		<-a.workerDone
	}
	if a.state != nil {
		_ = a.state.Close()
	}
	_ = a.instance.Close()
}

func (a *Application) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/admin" && !strings.HasPrefix(r.URL.Path, "/admin/") {
		a.config.Load().public.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self' https:; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	if r.URL.Path == "/admin/style.css" && r.Method == http.MethodGet {
		css, _ := resources.ReadFile("admin.css")
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(css)
		return
	}
	if r.Method == http.MethodPost && !a.auth.sameOrigin(r) {
		http.Error(w, "Invalid request origin", http.StatusForbidden)
		return
	}
	if r.URL.Path == "/admin/login" {
		a.login(w, r)
		return
	}
	session, ok := a.auth.lookup(r, time.Now())
	if !ok {
		if r.Method == http.MethodGet {
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		} else {
			http.Error(w, "Authentication required", http.StatusUnauthorized)
		}
		return
	}
	if r.Method == http.MethodPost {
		if r.URL.Path == "/admin/imports/upload" {
			a.upload(w, r, session.csrf)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 96<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid form", http.StatusBadRequest)
			return
		}
		if !hmac.Equal([]byte(r.PostForm.Get("csrf")), []byte(session.csrf)) {
			http.Error(w, "Invalid CSRF token", http.StatusForbidden)
			return
		}
	}
	a.routes.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), csrfKey{}, session.csrf)))
}

type csrfKey struct{}

type page struct {
	Title, Section, CSRF, Message string
	Data                          any
}

func (a *Application) render(w http.ResponseWriter, r *http.Request, section, title string, data any) {
	token, _ := r.Context().Value(csrfKey{}).(string)
	a.renderPage(w, http.StatusOK, page{Title: title, Section: section, CSRF: token, Data: data})
}

func (a *Application) renderPage(w http.ResponseWriter, status int, view page) {
	var output bytes.Buffer
	if err := a.pages.ExecuteTemplate(&output, "layout", view); err != nil {
		log.Print("Commerce Admin template rendering failed")
		http.Error(w, "Administration page unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(output.Bytes())
}

func (a *Application) login(w http.ResponseWriter, r *http.Request) {
	show := func(status int, message string) {
		a.renderPage(w, status, page{Title: "Sign in", Section: "login", CSRF: a.auth.loginToken(w), Message: message})
	}
	switch r.Method {
	case http.MethodGet:
		show(http.StatusOK, "")
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil || !a.auth.validLoginToken(r, r.PostForm.Get("csrf")) {
			http.Error(w, "Invalid login request", http.StatusForbidden)
			return
		}
		now := time.Now()
		accepted, limited := a.auth.verify(r.PostForm.Get("password"), now)
		if limited {
			w.Header().Set("Retry-After", "60")
			show(http.StatusTooManyRequests, "Too many sign-in attempts. Try again in a minute.")
			return
		}
		event := "login_failed"
		if accepted {
			event = "login_success"
		}
		if err := auditEvent(r.Context(), a.state, event, "admin"); err != nil {
			http.Error(w, "Sign-in unavailable", http.StatusServiceUnavailable)
			return
		}
		if !accepted {
			show(http.StatusUnauthorized, "Sign-in failed.")
			return
		}
		adminCookie(w, csrfCookie, "", -1)
		a.auth.issue(w, now)
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method unavailable", http.StatusMethodNotAllowed)
	}
}
