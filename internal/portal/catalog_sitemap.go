package portal

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"strconv"
)

const sitemapNamespace = "http://www.sitemaps.org/schemas/sitemap/0.9"
const sitemapProductPageSize = 1000

type sitemapIndex struct {
	XMLName xml.Name   `xml:"sitemapindex"`
	XMLNS   string     `xml:"xmlns,attr"`
	Pages   []location `xml:"sitemap"`
}

func sendXML(w http.ResponseWriter, r *http.Request, document any) {
	data, err := xml.Marshal(document)
	if err != nil {
		http.Error(w, "Sitemap unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	if r.Method != http.MethodHead {
		w.Write(append([]byte(xml.Header), data...))
	}
}

func (c catalogWeb) sitemapRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /sitemaps/products.xml", func(w http.ResponseWriter, r *http.Request) {
		index := sitemapIndex{XMLNS: sitemapNamespace}
		if c.source != nil {
			count, err := c.source.ProductGroupCount(r.Context())
			if err != nil {
				http.Error(w, "Product sitemap temporarily unavailable", http.StatusServiceUnavailable)
				return
			}
			for i := 1; i <= (count+sitemapProductPageSize-1)/sitemapProductPageSize; i++ {
				index.Pages = append(index.Pages, location{fmt.Sprintf("%s/sitemaps/products/%d", c.origin, i)})
			}
		}
		sendXML(w, r, index)
	})
	mux.HandleFunc("GET /sitemaps/products/{page}", func(w http.ResponseWriter, r *http.Request) {
		page, err := strconv.Atoi(r.PathValue("page"))
		if c.source == nil || err != nil || page < 1 || page > 3000 {
			http.NotFound(w, r)
			return
		}
		keys, err := c.source.ProductKeys(r.Context(), sitemapProductPageSize, (page-1)*sitemapProductPageSize)
		if err != nil {
			http.Error(w, "Product sitemap temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		if len(keys) == 0 {
			http.NotFound(w, r)
			return
		}
		document := urlSet{XMLNS: sitemapNamespace}
		for _, key := range keys {
			if _, ok := c.stores[key.Store]; ok {
				document.URLs = append(document.URLs, location{c.origin + productPath(key)})
			}
		}
		sendXML(w, r, document)
	})
}
