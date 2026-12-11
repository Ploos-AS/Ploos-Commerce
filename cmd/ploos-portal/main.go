package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/admin"
	"github.com/Ploos-AS/Ploos-Commerce/internal/buildinfo"
	"github.com/Ploos-AS/Ploos-Commerce/internal/feeds"
	"github.com/Ploos-AS/Ploos-Commerce/internal/merchant"
	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var db *feeds.Database
	var err error
	if path := os.Getenv("COMMERCE_CATALOG_DB"); path != "" {
		db, err = feeds.Open(ctx, path)
		if err != nil {
			log.Fatal(err)
		}
		defer db.Close()
	}
	buildPublic := func(env func(string) string, catalog portal.ProductCatalog) (http.Handler, error) {
		return portal.NewWithProductCatalog(env, os.DirFS("assets"), catalog)
	}
	var handler http.Handler
	console, err := admin.Open(ctx, os.Getenv, db, buildPublic, buildinfo.Revision())
	if err != nil {
		log.Fatal(err)
	}
	if console != nil {
		defer console.Close()
		handler = console
	} else {
		var catalog portal.ProductCatalog
		if db != nil {
			catalog = db
		}
		handler, err = buildPublic(os.Getenv, catalog)
		if err != nil {
			log.Fatal(err)
		}
		exports, err := merchant.Load(os.Getenv)
		if err != nil {
			log.Fatal(err)
		}
		handler = (merchant.Service{Config: exports}).Handler(handler)
	}
	addr := os.Getenv("PORTAL_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	server := &http.Server{
		Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: time.Minute,
	}
	result := make(chan error, 1)
	go func() { result <- server.ListenAndServe() }()
	select {
	case err := <-result:
		log.Fatal(err)
	case <-ctx.Done():
		deadline, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(deadline); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}
}
