package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/scripts/suite/testkey"
)

// version is of the key and of what is kept: another reads nothing of this one's.
const version = "1"

const (
	keptFor   = 14 * 24 * time.Hour // since it was last asked for
	keptByKey = 16                  // results of the same code with other files
)

// result is a package that passed.
type result struct {
	Inputs  []testkey.Input `json:"inputs"`
	Output  string          `json:"output"` // what it printed, of the packages whose report is shown
	Seconds float64         `json:"seconds"`
	When    time.Time       `json:"when"`
	Where   string          `json:"where"`
}

// store is the directory of results: a file for each key.
type store struct{ dir string }

func (s store) file(key string) string { return filepath.Join(s.dir, key[:2], key+".json") }

// load is what passed under a key, the newest first. A file that can't be read holds nothing.
func (s store) load(key string) []result {
	data, err := os.ReadFile(s.file(key))
	if err != nil {
		return nil
	}
	var rs []result
	if json.Unmarshal(data, &rs) != nil {
		return nil
	}
	return rs
}

// used keeps a key's results for longer.
func (s store) used(key string, now time.Time) { _ = os.Chtimes(s.file(key), now, now) }

// save adds a result. Of two runs that save at once, one is lost, and runs again.
func (s store) save(key string, r result) error {
	rs := append([]result{r}, s.load(key)...)
	data, err := json.Marshal(rs[:min(len(rs), keptByKey)])
	if err != nil {
		return fmt.Errorf("%w: %w", errSuite, err)
	}
	dir := filepath.Dir(s.file(key))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("%w: %w", errSuite, err)
	}
	f, err := os.CreateTemp(dir, "new-")
	if err != nil {
		return fmt.Errorf("%w: %w", errSuite, err)
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), s.file(key))
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("%w: %w", errSuite, err)
	}
	return nil
}

// trim removes what hasn't been asked for in a while.
func (s store) trim(now time.Time) {
	_ = filepath.WalkDir(s.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".json") && !strings.HasPrefix(d.Name(), "new-") {
			return nil //nolint:nilerr // what can't be read is left
		}
		if info, err := d.Info(); err == nil && now.Sub(info.ModTime()) > keptFor {
			_ = os.Remove(path) //nolint:gosec // G122: this command's own directory
		}
		return nil
	})
}
