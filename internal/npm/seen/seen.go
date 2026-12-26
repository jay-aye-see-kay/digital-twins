// Package seen reads what npm's public registry and its downloads API were seen to answer
// (captures/20261226T162000Z-npm-public/, docs/public-npm.md), for tests to hold the
// description and the twin against. It is observed, not captured: agreement with it is no
// fidelity evidence.
package seen

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/restdesc"
)

// Dir is where the files are, from the root of the repository.
const Dir = "captures/20261226T162000Z-npm-public"

// ErrFile means a file isn't what the capture script writes.
var ErrFile = errors.New("not an exchange of the public evidence")

// Answer is one request, by nobody, and what came back.
type Answer struct {
	// Number is the file's, by which the documents cite it: 24 is O024.
	Number  int
	Method  string
	URL     *url.URL
	Request http.Header
	Status  int
	Header  http.Header
	// Body is what the answer's JSON was before scripts/capture/public-npm.jq cut it down,
	// as far as the file tells: what it says was there and leaves out is a
	// restdesc.Unknown, a list may be its ends alone, and a person is a number. It is nil for
	// no body.
	Body any
}

// Media is the answer's media type, without its parameters, or "" for no body.
func (a Answer) Media() string {
	if a.Body == nil {
		return ""
	}
	media, _, err := mime.ParseMediaType(a.Header.Get("Content-Type"))
	if err != nil {
		return ""
	}
	return media
}

// Read is every answer, in the order of the files. root is the root of the repository.
func Read(tb testing.TB, root string) []Answer {
	tb.Helper()
	all, err := read(os.DirFS(filepath.Join(root, filepath.FromSlash(Dir))))
	if err != nil {
		tb.Fatal(err)
	}
	return all
}

func read(files fs.FS) ([]Answer, error) {
	names, err := fs.Glob(files, "*.json")
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	var out []Answer
	for _, name := range names {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, fmt.Errorf("read: %w", err)
		}
		a, note, err := parse(name, data)
		if err != nil {
			return nil, err
		}
		if !note {
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no files", ErrFile)
	}
	return out, nil
}

// file is what the script writes.
type file struct {
	Kind    string `json:"kind"`
	Persona string `json:"persona"`
	Request struct {
		Method  string      `json:"method"`
		URL     string      `json:"url"`
		Headers [][2]string `json:"headers"`
	} `json:"request"`
	Response struct {
		Status  int         `json:"status"`
		Headers [][2]string `json:"headers"`
		Body    any         `json:"body"`
	} `json:"response"`
}

func parse(name string, data []byte) (a Answer, note bool, err error) {
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return Answer{}, false, fmt.Errorf("%w: %s: %w", ErrFile, name, err)
	}
	if f.Kind == "note" {
		return Answer{}, true, nil
	}
	number, err := strconv.Atoi(name[:min(3, len(name))])
	if err != nil || f.Kind != "exchange" || f.Persona != "anon" {
		return Answer{}, false, fmt.Errorf("%w: %s is %q of %q", ErrFile, name, f.Kind, f.Persona)
	}
	at, err := url.Parse(f.Request.URL)
	if err != nil {
		return Answer{}, false, fmt.Errorf("%w: %s: %w", ErrFile, name, err)
	}
	return Answer{
		Number: number, Method: f.Request.Method, URL: at, Request: header(f.Request.Headers),
		Status: f.Response.Status, Header: header(f.Response.Headers), Body: whole(f.Response.Body),
	}, false, nil
}

func header(pairs [][2]string) http.Header {
	h := http.Header{}
	for _, p := range pairs {
		h.Add(p[0], p[1])
	}
	return h
}

// whole undoes what public-npm.jq adds to a body and marks what it took out.
func whole(v any) any {
	switch v := v.(type) {
	case []any:
		for i := range v {
			v[i] = whole(v[i])
		}
	case map[string]any:
		return wholeObject(v)
	}
	return v
}

func wholeObject(o map[string]any) any {
	if members, ok := o["members"].([]any); ok { // a packument, or a version's manifest
		delete(o, "members")
		for _, count := range []string{"versions_count", "deprecated_count", "time_count"} {
			delete(o, count)
		}
		for _, m := range members {
			if name, _ := m.(string); o[name] == nil || name == "users" {
				o[name] = restdesc.Unknown{}
			}
		}
	}
	_, list := o["objects"]
	if _, counts := o["downloads"]; (list || counts) && o["count"] != nil {
		delete(o, "count")
		delete(o, "sum")
	}
	if access, ok := o["access"].(map[string]any); ok && o["count"] != nil && len(o) == 2 {
		return access // some of a list of packages
	}
	if _, ok := o["payloadType"]; ok { // a bundle's envelope: what its payload says, read
		delete(o, "statement")
	}
	for k, v := range o {
		o[k] = whole(v)
	}
	return o
}
