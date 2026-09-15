package shopfeed

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Dump is a pulled catalogue, read back from the directory cmd/shopfeed wrote.
type Dump struct {
	Shops      []Shop
	Categories []*Category
	Brands     []Brand
	Items      []Item
}

// Load reads a catalogue directory.
//
// Items are read leniently: a line that does not parse is reported and
// skipped rather than failing the load, because one malformed record out of
// eleven thousand is a reason to look at that record, not a reason to have no
// catalogue.
func Load(dir string) (*Dump, error) {
	var d Dump

	if err := readJSON(filepath.Join(dir, "shops.json"), &d.Shops); err != nil {
		return nil, err
	}
	if err := readJSON(filepath.Join(dir, "categories.json"), &d.Categories); err != nil {
		return nil, err
	}
	if err := readJSON(filepath.Join(dir, "brands.json"), &d.Brands); err != nil {
		return nil, err
	}

	f, err := os.Open(filepath.Join(dir, "items.jsonl"))
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 8<<20)

	seen := make(map[int64]struct{}, 12000)
	line := 0
	for sc.Scan() {
		line++
		var it Item
		if err := json.Unmarshal(sc.Bytes(), &it); err != nil {
			fmt.Fprintf(os.Stderr, "items.jsonl line %d: %v\n", line, err)
			continue
		}
		// A resumed pull can write an id twice if it was interrupted between
		// the write and the flush. The later line is the fresher read.
		if _, dup := seen[it.ID]; dup {
			for i := range d.Items {
				if d.Items[i].ID == it.ID {
					d.Items[i] = it
					break
				}
			}
			continue
		}
		seen[it.ID] = struct{}{}
		d.Items = append(d.Items, it)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("items.jsonl: %w", err)
	}
	return &d, nil
}

// ItemIDsOnDisk reads only the ids out of an items file, for resuming a pull.
// A missing file is an empty set, not an error.
func ItemIDsOnDisk(path string) (map[int64]struct{}, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[int64]struct{}{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	ids := make(map[int64]struct{}, 12000)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 8<<20)
	for sc.Scan() {
		var row struct {
			ID int64 `json:"id"`
		}
		if json.Unmarshal(sc.Bytes(), &row) == nil && row.ID > 0 {
			ids[row.ID] = struct{}{}
		}
	}
	return ids, sc.Err()
}

func readJSON(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}
