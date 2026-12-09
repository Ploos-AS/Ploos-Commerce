package readiness

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

func productionPage(ctx context.Context, path string) (string, error) {
	client := &http.Client{
		Timeout:       8 * time.Second,
		Transport:     &http.Transport{TLSHandshakeTimeout: 5 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, portal.ProductionOrigin+path, nil)
	if err != nil {
		return "", err
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.TLS == nil {
		return "", fmt.Errorf("expected HTTP 200 over trusted TLS, got %d", res.StatusCode)
	}
	const max = 2 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil {
		return "", err
	}
	if len(body) > max {
		return "", errors.New("HTML probe response exceeds 2 MiB")
	}
	return string(body), nil
}

func hasVerificationTag(body, name, token string) bool {
	return strings.Contains(body, `<meta name="`+name+`" content="`+html.EscapeString(token)+`">`)
}

func matchesDisplayedPrice(body string, p portal.Product) bool {
	_, detail, found := strings.Cut(body, `<p class="detail-price">`)
	detail, _, closed := strings.Cut(detail, "</p>")
	return found && closed && strings.Contains(detail, html.EscapeString(p.Price+" "+p.Currency)) &&
		strings.Contains(body, `rel="canonical" href="`+portal.ProductionOrigin+`/products/`)
}
