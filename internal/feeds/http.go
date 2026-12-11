package feeds

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

type ImportError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	HTTPStatus int    `json:"http_status,omitempty"`
	retry      bool
}

func (e *ImportError) Error() string { return e.Code + ": " + e.Message }

type Fetcher struct {
	client   *http.Client
	hosts    map[string]bool
	maxBytes int64
	decoder  Decoder
}

func NewFetcher(hosts []string, timeout time.Duration, maxBytes int64, maxProducts int) (*Fetcher, error) {
	f := &Fetcher{hosts: make(map[string]bool), maxBytes: maxBytes, decoder: Decoder{MaxProducts: maxProducts}}
	for _, entry := range hosts {
		host := strings.ToLower(strings.TrimSpace(entry))
		if host == "" {
			continue
		}
		if !validHostname(host) {
			return nil, errors.New("FEED_TRUSTED_HOSTS requires exact DNS hostnames")
		}
		f.hosts[host] = true
	}
	f.client = &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DisableCompression:     true,
			DialContext:            f.dial,
			TLSHandshakeTimeout:    10 * time.Second,
			IdleConnTimeout:        30 * time.Second,
			MaxResponseHeaderBytes: 64 << 10,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return &ImportError{Code: "redirect", Message: "too many feed redirects"}
			}
			return f.validateURL(req.URL)
		},
	}
	return f, nil
}

func validHostname(value string) bool {
	if len(value) > 253 || !strings.Contains(value, ".") || net.ParseIP(value) != nil {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if len(label) == 0 || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func (f *Fetcher) validateURL(u *url.URL) error {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" ||
		(u.Port() != "" && u.Port() != "443") || !f.hosts[strings.ToLower(u.Hostname())] {
		return &ImportError{Code: "untrusted_url", Message: "feed URL or redirect is outside the configured HTTPS host allowlist"}
	}
	return nil
}

// Resolve and validate IPs in the dial function itself, so the TLS connection
// uses the same address that was checked even if a later DNS answer changes.
func (f *Fetcher) dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "443" || !f.hosts[strings.ToLower(host)] {
		return nil, &ImportError{Code: "untrusted_url", Message: "unexpected feed connection address"}
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host+".")
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if !publicAddress(ip) {
			return nil, &ImportError{Code: "untrusted_address", Message: "trusted feed host resolved to a non-public address"}
		}
	}
	var dialer net.Dialer
	var lastErr error = errors.New("feed host has no usable public address")
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

var blockedNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2002::/16"),
}
var globalIPv6 = netip.MustParsePrefix("2000::/3")

func publicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !globalIPv6.Contains(ip)) {
		return false
	}
	for _, blocked := range blockedNetworks {
		if blocked.Contains(ip) {
			return false
		}
	}
	return true
}

var errSize = errors.New("encoded or decoded response exceeds configured byte limit")

type boundedReader struct {
	source    io.Reader
	remaining int64
}

func (r *boundedReader) Read(p []byte) (int, error) {
	if int64(len(p)) > r.remaining {
		p = p[:r.remaining+1]
	}
	n, err := r.source.Read(p)
	if int64(n) > r.remaining {
		return 0, errSize
	}
	r.remaining -= int64(n)
	return n, err
}

// ValidateSource checks feed URL scope without making a network request.
func (f *Fetcher) ValidateSource(store portal.Store) error {
	u, err := url.Parse(store.FeedURL)
	if err != nil {
		return &ImportError{Code: "untrusted_url", Message: "invalid feed URL"}
	}
	return f.validateURL(u)
}

func (f *Fetcher) response(ctx context.Context, store portal.Store) (*http.Response, error) {
	u, err := url.Parse(store.FeedURL)
	if err != nil {
		return nil, &ImportError{Code: "untrusted_url", Message: "invalid feed URL"}
	}
	if err := f.validateURL(u); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, &ImportError{Code: "untrusted_url", Message: "invalid feed request"}
	}
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("Accept", "application/rss+xml, application/xml, text/xml")
	res, err := f.client.Do(req)
	if err != nil {
		var structured *ImportError
		if errors.As(err, &structured) {
			return nil, structured
		}
		return nil, &ImportError{Code: "transport", Message: "feed request failed or timed out", retry: true}
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, &ImportError{Code: "http_status", Message: fmt.Sprintf("feed returned HTTP %d", res.StatusCode),
			HTTPStatus: res.StatusCode, retry: res.StatusCode == 429 || res.StatusCode == 408 || res.StatusCode >= 500}
	}
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if media == "text/html" || media == "application/xhtml+xml" {
		res.Body.Close()
		return nil, &ImportError{Code: "html", Message: "feed returned HTML instead of RSS XML"}
	}
	if res.ContentLength > f.maxBytes {
		res.Body.Close()
		return nil, &ImportError{Code: "size", Message: errSize.Error()}
	}
	return res, nil
}

func (f *Fetcher) Fetch(ctx context.Context, store portal.Store) ([]portal.Product, error) {
	res, err := f.response(ctx, store)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return f.decode(res.Body, strings.ToLower(strings.TrimSpace(res.Header.Get("Content-Encoding"))), store)
}

// SourceMetadata describes HTTP delivery. It does not attest when offer data changed.
type SourceMetadata struct {
	Host, Age, Date, LastModified string
}

// Download saves the upstream bytes using the same HTTPS and address policy as Fetch.
func (f *Fetcher) Download(ctx context.Context, store portal.Store, destination io.Writer) (SourceMetadata, error) {
	res, err := f.response(ctx, store)
	if err != nil {
		return SourceMetadata{}, err
	}
	defer res.Body.Close()
	switch strings.ToLower(strings.TrimSpace(res.Header.Get("Content-Encoding"))) {
	case "", "identity", "gzip":
	default:
		return SourceMetadata{}, &ImportError{Code: "encoding", Message: "unsupported feed content encoding"}
	}
	if _, err := io.Copy(destination, &boundedReader{source: res.Body, remaining: f.maxBytes}); err != nil {
		return SourceMetadata{}, responseError(err)
	}
	return SourceMetadata{
		Host: res.Request.URL.Hostname(), Age: res.Header.Get("Age"), Date: res.Header.Get("Date"),
		LastModified: res.Header.Get("Last-Modified"),
	}, nil
}

func ValidSourceHost(host string) bool { return validHostname(host) }

func (f *Fetcher) decode(body io.Reader, encoding string, store portal.Store) ([]portal.Product, error) {
	var source io.Reader = &boundedReader{source: body, remaining: f.maxBytes}
	switch encoding {
	case "", "identity":
	case "gzip":
		gz, err := gzip.NewReader(source)
		if err != nil {
			return nil, responseError(err)
		}
		defer gz.Close()
		source = gz
	default:
		return nil, &ImportError{Code: "encoding", Message: "unsupported feed content encoding"}
	}
	products, err := f.decoder.DecodeXML(&boundedReader{source: source, remaining: f.maxBytes}, store)
	if err != nil {
		return nil, responseError(err)
	}
	return products, nil
}

func responseError(err error) *ImportError {
	if errors.Is(err, errSize) {
		return &ImportError{Code: "size", Message: errSize.Error()}
	}
	var networkErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &networkErr) {
		return &ImportError{Code: "transport", Message: "feed response was interrupted or timed out", retry: true}
	}
	return &ImportError{Code: "invalid_feed", Message: err.Error()}
}
