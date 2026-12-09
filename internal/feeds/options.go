package feeds

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Options struct {
	DBPath                string
	Hosts                 []string
	Timeout, Interval     time.Duration
	MaxBytes              int64
	MaxProducts, Attempts int
}

func LoadOptions(env func(string) string) (Options, error) {
	o := Options{DBPath: env("COMMERCE_CATALOG_DB"), Hosts: strings.Split(env("FEED_TRUSTED_HOSTS"), ",")}
	if o.DBPath == "" {
		o.DBPath = "commerce.sqlite3"
	}
	var err error
	o.Timeout, err = duration(env, "FEED_TIMEOUT", 45*time.Second)
	if err != nil || o.Timeout <= 0 {
		return o, fmt.Errorf("FEED_TIMEOUT must be a positive duration")
	}
	o.Interval, err = duration(env, "FEED_IMPORT_INTERVAL", 0)
	if err != nil || o.Interval < 0 {
		return o, fmt.Errorf("FEED_IMPORT_INTERVAL must be zero or a positive duration")
	}
	o.MaxBytes, err = number(env, "FEED_MAX_BYTES", 32<<20, 256<<20)
	if err != nil {
		return o, err
	}
	products, err := number(env, "FEED_MAX_PRODUCTS", 50000, 250000)
	if err != nil {
		return o, err
	}
	o.MaxProducts = int(products)
	attempts, err := number(env, "FEED_ATTEMPTS", 3, 8)
	o.Attempts = int(attempts)
	return o, err
}

func duration(env func(string) string, key string, fallback time.Duration) (time.Duration, error) {
	if raw := env(key); raw != "" {
		return time.ParseDuration(raw)
	}
	return fallback, nil
}

func number(env func(string) string, key string, fallback, max int64) (int64, error) {
	if raw := env(key); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1 || n > max {
			return 0, fmt.Errorf("%s must be between 1 and %d", key, max)
		}
		return n, nil
	}
	return fallback, nil
}
