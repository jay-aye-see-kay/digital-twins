// Package release publishes a version of a package from a CI job, with npm's own client. It
// is an example to copy, and is run by the command one folder up, whose comment says how.
//
// What it does (Run): it publishes the version under a dist-tag that nobody installs by
// accident, waits until the registry has it, and only then has latest move to it. Then it
// deprecates what is too old.
//
// What to keep when you change that:
//
//   - A job is run again. A version that is there can't be published twice, and npm refuses a
//     deprecation that says nothing new, so each step looks first and is left out if it is done.
//   - A publish that says 404 has a bad token, more often than not: npm doesn't tell who may
//     not see a package that there is one.
//   - A package.json may name a registry of its own (publishConfig), which beats .npmrc and
//     the environment. Only a flag beats that, so the registry is given as one, always. Without
//     it, a trial run against a twin publishes to the real npm.
//   - The registry may take some minutes to show what was published.
package release

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

var (
	// ErrSettings means that the job wasn't told something that it needs.
	ErrSettings = errors.New("settings")
	// ErrNPM means that npm failed. What it said is in the error.
	ErrNPM = errors.New("npm failed")
)

// tokenEnv is where npm finds the token, which is in no file and no list of processes. It is
// the name that actions/setup-node has for it.
const tokenEnv = "NODE_AUTH_TOKEN" //nolint:gosec // G101: a name, not a token

// Settings are what the job has to be told.
type Settings struct {
	Registry string // its address: https://registry.npmjs.org/, or a twin's
	// Token is a granular access token that may write the package and bypasses two-factor
	// authentication, or what a trusted publisher was given.
	Token string
	NPM   string // the program, "" for the npm on PATH
	// Again waits before the registry is asked again whether it has the version.
	Again func(context.Context) error
	Log   *slog.Logger // nil for none
}

// Order is a version to release.
type Order struct {
	Dir    string // of the package: what npm publish packs
	Access string // "public" or "restricted", or "" to leave it as it is
	// Tag is what it is published under, "" for next.
	Tag string
	// Latest has latest move to it, once it is there.
	Latest bool
	// Deprecate is a range such as <2, and Because what is said of each version in it.
	Deprecate, Because string
}

// Result is what the job did. What had been done before isn't in it.
type Result struct {
	Name, Version string
	Published     bool
	Tagged        []string // the dist-tags that were moved to it afterwards
	Deprecated    []string // the versions, but for prereleases, which npm view leaves out of a range
}

// job is a run of npm after another.
type job struct {
	Settings

	name   string
	config string // an .npmrc, which names the token's variable
}

// Run releases a version. What was done when it fails is in the Result, and running it again
// goes on from there.
func Run(ctx context.Context, s Settings, o Order) (Result, error) {
	at, err := url.Parse(s.Registry)
	if err != nil || at.Host == "" || s.Token == "" || o.Dir == "" || s.Again == nil || (o.Deprecate == "") != (o.Because == "") {
		return Result{}, fmt.Errorf("%w: a registry's address, a token, a package's directory, and why a range is deprecated", ErrSettings)
	}
	s.NPM = cmp.Or(s.NPM, "npm")
	if s.Log == nil {
		s.Log = slog.New(slog.DiscardHandler)
	}
	var out Result
	if out.Name, out.Version, err = named(o.Dir); err != nil {
		return out, err
	}
	home, err := os.MkdirTemp("", "release-")
	if err != nil {
		return out, fmt.Errorf("a directory for npm's settings: %w", err)
	}
	defer os.RemoveAll(home) //nolint:errcheck // of the system's temporary files
	j := job{Settings: s, name: out.Name, config: filepath.Join(home, ".npmrc")}
	line := "//" + at.Host + strings.TrimSuffix(at.Path, "/") + "/:_authToken=${" + tokenEnv + "}\n"
	if err := os.WriteFile(j.config, []byte(line), 0o600); err != nil {
		return out, fmt.Errorf("npm's settings: %w", err)
	}
	return out, j.run(ctx, o, &out)
}

// named is what the package.json in a directory says that it is.
func named(dir string) (name, version string, err error) {
	raw, err := os.ReadFile(filepath.Join(dir, "package.json")) //nolint:gosec // G304: the package to release
	if err != nil {
		return "", "", fmt.Errorf("the package: %w", err)
	}
	var p struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", "", fmt.Errorf("the package.json: %w", err)
	}
	if p.Name == "" || p.Version == "" {
		return "", "", fmt.Errorf("%w: the package.json has no name or no version", ErrSettings)
	}
	return p.Name, p.Version, nil
}

func (j job) run(ctx context.Context, o Order, out *Result) error {
	this, err := j.versions(ctx, out.Version)
	if err != nil {
		return err
	}
	tag := cmp.Or(o.Tag, "next")
	if len(this) == 0 {
		args := []string{"publish", o.Dir, "--tag=" + tag}
		if o.Access != "" {
			args = append(args, "--access="+o.Access)
		}
		if _, err := j.npm(ctx, args...); err != nil {
			return err
		}
		out.Published = true
		j.Log.InfoContext(ctx, "published", "package", out.Name, "version", out.Version, "tag", tag)
	}
	for len(this) == 0 {
		if this, err = j.versions(ctx, out.Version); err != nil {
			return err
		}
		if len(this) == 0 {
			if err := j.Again(ctx); err != nil {
				return fmt.Errorf("wait for %s@%s to be there: %w", out.Name, out.Version, err)
			}
		}
	}
	// Here is where a job tries the version, as whoever installs it by its tag will have it.
	if o.Latest {
		if err := j.latest(ctx, out); err != nil {
			return err
		}
	}
	if o.Deprecate != "" {
		return j.deprecate(ctx, o, out)
	}
	return nil
}

// latest moves latest to the version, unless it is there.
func (j job) latest(ctx context.Context, out *Result) error {
	on, err := j.versions(ctx, "latest")
	if err != nil {
		return err
	}
	if len(on) == 1 && on[0].Version == out.Version {
		return nil
	}
	if _, err := j.npm(ctx, "dist-tag", "add", out.Name+"@"+out.Version, "latest"); err != nil {
		return err
	}
	out.Tagged = append(out.Tagged, "latest")
	j.Log.InfoContext(ctx, "moved latest", "package", out.Name, "version", out.Version)
	return nil
}

// tries is how often a deprecation is sent that npm says is from an old copy.
const tries = 3

// deprecate says of each version in a range why nobody should use it.
func (j job) deprecate(ctx context.Context, o Order, out *Result) error {
	for try := 1; ; try++ {
		in, err := j.versions(ctx, o.Deprecate)
		if err != nil {
			return err
		}
		var left []string
		for _, v := range in {
			if v.Deprecated != o.Because {
				left = append(left, v.Version)
			}
		}
		if slices.Contains(left, out.Version) {
			return fmt.Errorf("%w: %s has the version that is being released in it", ErrSettings, o.Deprecate)
		}
		if len(left) == 0 {
			return nil
		}
		_, err = j.npm(ctx, "deprecate", out.Name+"@"+o.Deprecate, o.Because)
		if err == nil {
			out.Deprecated = left
			j.Log.InfoContext(ctx, "deprecated", "package", out.Name, "versions", left)
			return nil
		}
		// npm sends all of the package back. If somebody has deprecated another version since
		// it was read, the registry refuses it with these words, and wants it read again.
		if try == tries || !strings.Contains(err.Error(), "deprecations must be strings") {
			return err
		}
	}
}

// version is what npm view says of one.
type version struct {
	Version    string `json:"version"`
	Deprecated string `json:"deprecated"`
}

// versions are those of the package that a version, a dist-tag or a range is for: none if
// there is none, or no such package yet.
func (j job) versions(ctx context.Context, spec string) ([]version, error) {
	raw, err := j.npm(ctx, "view", j.name+"@"+spec, "name", "version", "deprecated", "--json")
	if err != nil {
		var said struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &said) == nil && said.Error.Code == "E404" {
			return nil, nil
		}
		return nil, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var several []version // or one by itself
	if json.Unmarshal(raw, &several) == nil {
		return several, nil
	}
	one := make([]version, 1)
	if err := json.Unmarshal(raw, &one[0]); err != nil {
		return nil, fmt.Errorf("%w: npm view printed %s: %w", ErrNPM, raw, err)
	}
	return one, nil
}

// npm runs npm with the job's registry and token, and is what it printed. The registry is
// also that of the package's scope, which an .npmrc may have one for.
func (j job) npm(ctx context.Context, args ...string) ([]byte, error) {
	flags := []string{"--registry=" + j.Registry}
	if scope, _, ok := strings.Cut(j.name, "/"); ok {
		flags = append(flags, "--"+scope+":registry="+j.Registry)
	}
	cmd := exec.CommandContext(ctx, j.NPM, append(args, flags...)...) //nolint:gosec // G204: npm
	cmd.Env = append(os.Environ(), "npm_config_userconfig="+j.config, tokenEnv+"="+j.Token)
	var out, said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &said
	if err := cmd.Run(); err != nil {
		return out.Bytes(), fmt.Errorf("%w: npm %s: %w\n%s", ErrNPM, args[0], err, said.Bytes())
	}
	return out.Bytes(), nil
}
