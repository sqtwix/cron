package orgp

import (
	"archive/zip"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const compressedLimit int64 = 128 << 20
const expandedLimit uint64 = 2 << 30

func (c *Client) Download(ctx context.Context) (*os.File, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"gtfs/feed.zip", nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GTFS download status %d", res.StatusCode)
	}
	if res.ContentLength > compressedLimit {
		return nil, fmt.Errorf("GTFS archive too large")
	}
	file, err := os.CreateTemp("", "orgp-feed-*.zip")
	if err != nil {
		return nil, err
	}
	n, err := io.Copy(file, io.LimitReader(res.Body, compressedLimit+1))
	if err == nil && n > compressedLimit {
		err = fmt.Errorf("GTFS archive too large")
	}
	if err != nil {
		file.Close()
		os.Remove(file.Name())
		return nil, err
	}
	return file, nil
}

type Feed struct{ files map[string]*zip.File }

func OpenFeed(file *os.File) (*Feed, error) {
	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if stat.Size() > compressedLimit {
		return nil, fmt.Errorf("GTFS archive too large")
	}
	z, err := zip.NewReader(file, stat.Size())
	if err != nil {
		return nil, err
	}
	f := &Feed{files: map[string]*zip.File{}}
	var total uint64
	for _, entry := range z.File {
		switch entry.Name {
		case "stops.txt", "routes.txt", "trips.txt", "stop_times.txt":
			if f.files[entry.Name] != nil || entry.UncompressedSize64 > expandedLimit-total {
				return nil, fmt.Errorf("invalid GTFS archive entries")
			}
			total += entry.UncompressedSize64
			f.files[entry.Name] = entry
		}
	}
	if len(f.files) != 4 {
		return nil, fmt.Errorf("missing GTFS files")
	}
	return f, nil
}

// Rows returns a streaming reader that selects columns by header, independent of CSV column order.
func (f *Feed) Rows(name string, fields ...string) (func() ([]string, error), func() error, error) {
	file := f.files[name]
	if file == nil {
		return nil, nil, fmt.Errorf("unknown GTFS file %s", name)
	}
	body, err := file.Open()
	if err != nil {
		return nil, nil, err
	}
	reader := csv.NewReader(io.LimitReader(body, int64(file.UncompressedSize64)+1))
	header, err := reader.Read()
	if err != nil {
		body.Close()
		return nil, nil, err
	}
	positions := map[string]int{}
	for i, h := range header {
		h = strings.TrimPrefix(h, "\ufeff")
		if _, ok := positions[h]; ok {
			body.Close()
			return nil, nil, fmt.Errorf("duplicate GTFS column %s", h)
		}
		positions[h] = i
	}
	indexes := make([]int, len(fields))
	for i, k := range fields {
		p, ok := positions[k]
		if !ok {
			body.Close()
			return nil, nil, fmt.Errorf("%s missing %s", name, k)
		}
		indexes[i] = p
	}
	return func() ([]string, error) {
		row, err := reader.Read()
		if err != nil {
			return nil, err
		}
		result := make([]string, len(indexes))
		for i, p := range indexes {
			result[i] = row[p]
		}
		return result, nil
	}, body.Close, nil
}
