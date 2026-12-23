package npm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
)

// The packument's two forms, from npm's own description of them
// (docs/packages.md#installing). What GitHub's have is K13.

const (
	mediaJSON  = "application/json"
	mediaShort = "application/vnd.npm.install-v1+json"
)

// wantsShort is whether an Accept asks for the abbreviated form: it names it, and
// doesn't prefer JSON. Whatever else it says gets the full form.
func wantsShort(accept []string) bool {
	quality := map[string]float64{}
	for item := range strings.SplitSeq(strings.Join(accept, ","), ",") {
		media, params, err := mime.ParseMediaType(item)
		if err != nil {
			continue
		}
		q := 1.0
		if s, ok := params["q"]; ok {
			if q, err = strconv.ParseFloat(s, 64); err != nil {
				continue
			}
		}
		quality[media] = q
	}
	short := quality[mediaShort]
	return short > 0 && short >= quality[mediaJSON]
}

// object is a JSON object whose members have an order.
type object []field

type field struct {
	key   string
	value any
}

// MarshalJSON implements json.Marshaler.
func (o object) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			out.WriteByte(',')
		}
		key, err := encode(m.key)
		if err != nil {
			return nil, err
		}
		value, err := encode(m.value)
		if err != nil {
			return nil, err
		}
		out.Write(key)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// encode is a value as JSON, with <, > and & as they are.
func encode(v any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

// errNotObject means a manifest isn't what the domain admitted.
var errNotObject = errors.New("not a JSON object")

// readObject reads an object's members, in their order.
func readObject(raw json.RawMessage) (object, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return nil, errors.Join(errNotObject, err)
	}
	var o object
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, errors.Join(errNotObject, err)
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, errors.Join(errNotObject, err)
		}
		o = append(o, field{fmt.Sprint(key), value})
	}
	return o, nil
}

// get is a member's value as it was published, nil for none.
func (o object) get(key string) json.RawMessage {
	for _, m := range slices.Backward(o) { // the last wins, as in any reader
		if m.key == key {
			raw, _ := m.value.(json.RawMessage)
			return raw
		}
	}
	return nil
}

// only is the members with these names, in the object's order.
func (o object) only(keys ...string) object {
	return slices.DeleteFunc(slices.Clone(o), func(m field) bool { return !slices.Contains(keys, m.key) })
}

// with is the object with a member's value replaced, or added at its end.
func (o object) with(key string, value any) object {
	out := slices.DeleteFunc(slices.Clone(o), func(m field) bool { return m.key == key })
	at := slices.IndexFunc(o, func(m field) bool { return m.key == key })
	if at < 0 {
		at = len(out)
	}
	return slices.Insert(out, at, field{key, value})
}

// published is a version's manifest as it was published, but for its tarball's
// address: the client made that one up.
func published(origin string, n pkgdomain.Name, v pkgproj.NPMVersion) (object, error) {
	manifest, err := readObject(v.Manifest)
	if err != nil {
		return nil, fmt.Errorf("manifest of %s@%s: %w", n, v.Name, err)
	}
	dist, err := readObject(manifest.get("dist"))
	if err != nil {
		return nil, fmt.Errorf("dist of %s@%s: %w", n, v.Name, err)
	}
	return manifest.with("dist", dist.with("tarball", tarballURL(origin, n, v.Name, v.Tarball.Shasum))), nil
}

func tagsOf(tags []pkgproj.Tag) object {
	out := make(object, len(tags))
	for i, t := range tags {
		out[i] = field{t.Name, t.Version}
	}
	return out
}

// isoTime is a time as npm's description has it.
func isoTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// full is the whole packument. What it says of the package is what its latest
// version's manifest does.
func full(p pkgproj.Packument, name pkgdomain.Name, origin string) (object, error) {
	id, latest := name.String(), ""
	for _, t := range p.Tags {
		if t.Name == pkgdomain.LatestTag {
			latest = t.Version
		}
	}
	times := object{{"created", isoTime(p.Package.CreatedAt)}, {"modified", isoTime(p.Package.UpdatedAt)}}
	var versions, about object
	for _, v := range p.Versions {
		manifest, err := published(origin, name, v)
		if err != nil {
			return nil, err
		}
		versions = append(versions, field{v.Name, manifest})
		times = append(times, field{v.Name, isoTime(v.PublishedAt)})
		if v.Name == latest {
			about = manifest.only("author", "bugs", "contributors", "description", "homepage", "keywords", "license",
				"readme", "readmeFilename", "repository")
		}
	}
	return slices.Concat(object{
		{"_id", id}, {"name", id}, {"dist-tags", tagsOf(p.Tags)}, {"versions", versions}, {"time", times},
	}, about), nil
}

// abbreviated is the packument for an install: the members of each manifest that
// one needs, and no others. npm's description lacks acceptDependencies and libc,
// which its client reads (believed).
func abbreviated(p pkgproj.Packument, name pkgdomain.Name, origin string) (object, error) {
	var versions object
	for _, v := range p.Versions {
		manifest, err := published(origin, name, v)
		if err != nil {
			return nil, err
		}
		short := manifest.only("name", "version", "deprecated", "dependencies", "optionalDependencies", "devDependencies",
			"bundleDependencies", "peerDependencies", "peerDependenciesMeta", "acceptDependencies", "bin", "directories",
			"dist", "engines", "os", "cpu", "libc", "_hasShrinkwrap")
		if hasInstallScript(manifest.get("scripts")) {
			short = append(short, field{"hasInstallScript", true})
		}
		versions = append(versions, field{v.Name, short})
	}
	return object{
		{"name", name.String()}, {"modified", isoTime(p.Package.UpdatedAt)}, {"dist-tags", tagsOf(p.Tags)}, {"versions", versions},
	}, nil
}

// hasInstallScript is whether an install runs one of the package's scripts.
func hasInstallScript(raw json.RawMessage) bool {
	var scripts map[string]any
	if json.Unmarshal(raw, &scripts) != nil {
		return false // none, or nothing npm would run
	}
	for _, name := range []string{"preinstall", "install", "postinstall"} {
		if s, _ := scripts[name].(string); s != "" {
			return true
		}
	}
	return false
}
