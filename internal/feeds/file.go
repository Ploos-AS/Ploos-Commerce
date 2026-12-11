package feeds

import (
	"bufio"
	"os"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

func (f *Fetcher) readFile(filename string, store portal.Store) ([]portal.Product, error) {
	info, err := os.Stat(filename)
	if err != nil || !info.Mode().IsRegular() {
		return nil, &ImportError{Code: "file", Message: "feed path must point to a readable regular file"}
	}
	if info.Size() > f.maxBytes {
		return nil, &ImportError{Code: "size", Message: errSize.Error()}
	}
	file, err := os.Open(filename)
	if err != nil {
		return nil, &ImportError{Code: "file", Message: "could not open the local feed file"}
	}
	defer file.Close()
	source := bufio.NewReader(file)
	magic, _ := source.Peek(2)
	encoding := ""
	if len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		encoding = "gzip"
	}
	products, err := f.decode(source, encoding, store)
	if failure, ok := err.(*ImportError); ok && failure.Code == "transport" {
		return nil, &ImportError{Code: "invalid_feed", Message: "local feed is truncated or could not be read"}
	}
	return products, err
}
