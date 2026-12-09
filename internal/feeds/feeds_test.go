package feeds

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

var catTees = portal.Store{Slug: "cattees", FeedURL: "https://store.example.test/products.rss"}

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDecoder(t *testing.T) {
	valid := fixture(t, "spreadshop.xml")
	products, err := (Decoder{}).DecodeXML(strings.NewReader(valid), catTees)
	if err != nil || len(products) != 2 {
		t.Fatalf("products=%+v err=%v", products, err)
	}
	first, second := products[0], products[1]
	if first.StoreSlug != "cattees" || first.ID == second.ID || first.ItemGroupID != second.ItemGroupID ||
		first.Title != "Cat & Moon" || first.Description != "Cat motif for a T-shirt." ||
		first.Price != "249.00" || first.Currency != "NOK" || second.Currency != "EUR" ||
		first.Color != "Black" || first.Size != "M" || first.Gender != "unisex" ||
		first.AgeGroup != "adult" || first.Condition != "new" || first.GoogleProductCategory != "Apparel & Accessories > Clothing" {
		t.Fatalf("incorrect listing values: %+v %+v", first, second)
	}
	for _, tc := range []struct{ name, body, message string }{
		{"malformed", fixture(t, "malformed.xml"), "XML syntax"},
		{"HTML", fixture(t, "error.html"), "XML directives"},
		{"missing", strings.Replace(valid, "<g:id>shirt-black</g:id>", "", 1), "missing id"},
		{"duplicate", strings.Replace(valid, "shirt-white</g:id>", "shirt-black</g:id>", 1), "duplicate product ID"},
		{"trailing document", valid + "<rss/>", "single RSS"},
		{"empty catalog", "<rss><channel/></rss>", "no products"},
		{"wrong namespace", strings.Replace(valid, googleNS, "https://wrong.example.test", 1), "missing id"},
		{"invalid currency", strings.Replace(valid, "249.00 NOK", "249.00 nok", 1), "price or currency"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			products, err := (Decoder{}).DecodeXML(strings.NewReader(tc.body), catTees)
			if products != nil || err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("products=%+v err=%v", products, err)
			}
		})
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testFetcher(t *testing.T, limit int64, transport transportFunc) *Fetcher {
	t.Helper()
	f, err := NewFetcher([]string{"store.example.test"}, time.Second, limit, 100)
	if err != nil {
		t.Fatal(err)
	}
	f.client.Transport = transport
	return f
}

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), ContentLength: -1}
}

func TestFetchResponses(t *testing.T) {
	valid := fixture(t, "spreadshop.xml")
	var body bytes.Buffer
	writer := gzip.NewWriter(&body)
	if _, err := io.WriteString(writer, valid); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	compressed := body.String()
	for _, tc := range []struct {
		name, body, encoding, contentType, code string
		maxBytes                                int64
	}{
		{name: "gzip", body: compressed, encoding: "gzip", maxBytes: 1 << 20},
		{name: "plain size", body: valid, code: "size", maxBytes: 100},
		{name: "decoded size", body: compressed, encoding: "gzip", code: "size", maxBytes: int64(len(valid) - 1)},
		{name: "encoded size", body: compressed, encoding: "gzip", code: "size", maxBytes: int64(len(compressed) - 1)},
		{name: "broken gzip trailer", body: compressed[:len(compressed)-1], encoding: "gzip", code: "transport", maxBytes: 1 << 20},
		{name: "HTML content type", body: fixture(t, "error.html"), contentType: "text/html; charset=utf-8", code: "html", maxBytes: 1 << 20},
		{name: "HTML body", body: fixture(t, "error.html"), contentType: "application/xml", code: "invalid_feed", maxBytes: 1 << 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := testFetcher(t, tc.maxBytes, func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Accept-Encoding") != "gzip" {
					t.Fatal("feed request must accept gzip")
				}
				res := response(200, tc.body)
				res.Header.Set("Content-Encoding", tc.encoding)
				res.Header.Set("Content-Type", tc.contentType)
				return res, nil
			})
			products, err := f.Fetch(t.Context(), catTees)
			var failure *ImportError
			if tc.code == "" {
				if err != nil || len(products) != 2 {
					t.Fatalf("products=%d err=%v", len(products), err)
				}
			} else if !errors.As(err, &failure) || failure.Code != tc.code {
				t.Fatalf("expected %q, got %v", tc.code, err)
			}
		})
	}
}

func TestFeedTrustBoundary(t *testing.T) {
	for _, location := range []string{
		"https://other.example.test/feed", "http://store.example.test/feed",
		"https://store.example.test:8080/feed", "https://127.0.0.1/feed",
		"https://store.example.test.evil.test/feed",
	} {
		t.Run(location, func(t *testing.T) {
			calls := 0
			f := testFetcher(t, 1000, func(r *http.Request) (*http.Response, error) {
				calls++
				res := response(http.StatusFound, "")
				res.Header.Set("Location", location)
				return res, nil
			})
			_, err := f.Fetch(t.Context(), catTees)
			var failure *ImportError
			if !errors.As(err, &failure) || failure.Code != "untrusted_url" || calls != 1 {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
			untrusted := catTees
			untrusted.FeedURL = location
			_, err = f.Fetch(t.Context(), untrusted)
			if !errors.As(err, &failure) || failure.Code != "untrusted_url" || calls != 1 {
				t.Fatalf("initial URL calls=%d err=%v", calls, err)
			}
		})
	}
	for _, address := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "100.100.100.200", "::ffff:127.0.0.1", "fd00::1", "fe80::1"} {
		if publicAddress(netip.MustParseAddr(address)) {
			t.Errorf("accepted non-public address %s", address)
		}
	}
}
