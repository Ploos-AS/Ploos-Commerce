package merchant

import (
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"time"
)

type exporter struct {
	write  func(item) error
	finish func() error
}

func newExporter(w io.Writer, d Definition, now time.Time) (exporter, error) {
	switch d.Platform {
	case "google":
		return xmlExporter(w, d)
	case "json":
		return jsonExporter(w, d, now)
	default:
		return delimitedExporter(w, d)
	}
}

func commonFields(i item) [][2]string {
	return [][2]string{
		{"id", i.ID}, {"image_link", i.Image}, {"price", i.Price + " " + i.Currency}, {"availability", i.Availability},
		{"brand", i.Brand}, {"condition", i.Condition}, {"item_group_id", i.GroupID}, {"google_product_category", i.Category},
		{"product_type", i.ProductType}, {"color", i.Color}, {"size", i.Size}, {"gender", i.Gender}, {"age_group", i.AgeGroup},
		{"gtin", i.GTIN}, {"mpn", i.MPN}, {"identifier_exists", i.IdentifierExists}, {"availability_date", i.AvailabilityDate},
	}
}

func xmlExporter(w io.Writer, d Definition) (exporter, error) {
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return exporter{}, err
	}
	e := xml.NewEncoder(w)
	rss := xml.StartElement{Name: xml.Name{Local: "rss"}, Attr: []xml.Attr{
		{Name: xml.Name{Local: "version"}, Value: "2.0"},
		{Name: xml.Name{Local: "xmlns:g"}, Value: "http://base.google.com/ns/1.0"},
	}}
	channel := xml.StartElement{Name: xml.Name{Local: "channel"}}
	if err := e.EncodeToken(rss); err != nil {
		return exporter{}, err
	}
	if err := e.EncodeToken(channel); err != nil {
		return exporter{}, err
	}
	field := func(name, value string) error {
		return e.EncodeElement(value, xml.StartElement{Name: xml.Name{Local: name}})
	}
	for _, header := range [][2]string{{"title", "Ploos Commerce " + d.Name}, {"link", "https://" + d.VerifiedHost}, {"description", "Catalog of imported merchandise"}, {"language", d.Language}} {
		if err := field(header[0], header[1]); err != nil {
			return exporter{}, err
		}
	}
	return exporter{write: func(i item) error {
		el := xml.StartElement{Name: xml.Name{Local: "item"}}
		if err := e.EncodeToken(el); err != nil {
			return err
		}
		for _, v := range [][2]string{{"title", i.Title}, {"description", i.Description}, {"link", i.Link}} {
			if err := field(v[0], v[1]); err != nil {
				return err
			}
		}
		for _, v := range commonFields(i) {
			if v[1] != "" {
				if err := field("g:"+v[0], v[1]); err != nil {
					return err
				}
			}
		}
		return e.EncodeToken(el.End())
	}, finish: func() error {
		if err := e.EncodeToken(channel.End()); err != nil {
			return err
		}
		if err := e.EncodeToken(rss.End()); err != nil {
			return err
		}
		return e.Close()
	}}, nil
}

func jsonExporter(w io.Writer, d Definition, now time.Time) (exporter, error) {
	metadata, err := json.Marshal(struct {
		Version int    `json:"schema_version"`
		Feed    string `json:"feed"`
		Market
		GeneratedAt time.Time `json:"generated_at"`
	}{1, d.Name, d.Market, now})
	if err != nil {
		return exporter{}, err
	}
	if _, err := fmt.Fprintf(w, "%s,\"products\":[", metadata[:len(metadata)-1]); err != nil {
		return exporter{}, err
	}
	first := true
	return exporter{write: func(i item) error {
		if !first {
			if _, err := io.WriteString(w, ","); err != nil {
				return err
			}
		}
		first = false
		return json.NewEncoder(w).Encode(i)
	}, finish: func() error {
		_, err := io.WriteString(w, "]}\n")
		return err
	}}, nil
}

func delimitedExporter(w io.Writer, d Definition) (exporter, error) {
	header := []string{"id", "title", "description", "availability", "condition", "link", "image_link", "brand",
		"item_group_id", "google_product_category", "product_type", "color", "size", "gender", "age_group", "gtin", "mpn"}
	var write func([]string) error
	finish := func() error { return nil }
	if d.Platform == "microsoft" {
		header[9] = "product_category"
		header = append(header, "identifier_exists")
		if d.ShippingPrice != "" {
			header = append(header, "shipping(country:price)")
		}
		write = func(values []string) error {
			for i, v := range values {
				values[i] = strings.Join(strings.Fields(v), " ")
			}
			_, err := io.WriteString(w, strings.Join(values, "\t")+"\n")
			return err
		}
	} else {
		e := csv.NewWriter(w)
		write = e.Write
		finish = func() error { e.Flush(); return e.Error() }
	}
	if err := write(append(header, "price")); err != nil {
		return exporter{}, err
	}
	return exporter{finish: finish, write: func(i item) error {
		fields := []string{i.ID, i.Title, i.Description, i.Availability, i.Condition, i.Link, i.Image, i.Brand,
			i.GroupID, i.Category, i.ProductType, i.Color, i.Size, i.Gender, i.AgeGroup, i.GTIN, i.MPN}
		if d.Platform == "microsoft" {
			identifier := ""
			if i.IdentifierExists == "no" {
				identifier = "FALSE"
			}
			fields = append(fields, identifier)
			if d.ShippingPrice != "" {
				price, _ := fixedPrice(d.ShippingPrice, true)
				fields = append(fields, d.Country+":"+price)
			}
		}
		return write(append(fields, i.Price+" "+i.Currency))
	}}, nil
}
