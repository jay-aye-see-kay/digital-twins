package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// listeners are the origins' listeners. A registry with no address has none.
type listeners struct{ api, container, npm net.Listener }

// addresses is where the origins listen, "" for one that isn't served.
type addresses struct{ api, container, npm string }

// listen opens the listener of each origin that has an address, all or none.
func (o options) listen(ctx context.Context) (listeners, error) {
	var ls listeners
	var lc net.ListenConfig
	for _, l := range []struct {
		flag, addr string
		to         *net.Listener
	}{{"--addr", o.addr, &ls.api}, {"--container-addr", o.containerAddr, &ls.container}, {"--npm-addr", o.npmAddr, &ls.npm}} {
		if l.addr == "" && l.flag != "--addr" {
			continue
		}
		ln, err := lc.Listen(ctx, "tcp", l.addr)
		if err != nil {
			ls.close()
			return listeners{}, fmt.Errorf("listen: %s: %w", l.flag, err)
		}
		*l.to = ln
	}
	return ls, nil
}

func (ls listeners) each(fn func(net.Listener)) {
	for _, ln := range []net.Listener{ls.api, ls.container, ls.npm} {
		if ln != nil {
			fn(ln)
		}
	}
}

func (ls listeners) close() {
	ls.each(func(ln net.Listener) { _ = ln.Close() }) // a server may have closed it
}

func (ls listeners) addresses() addresses {
	of := func(ln net.Listener) string {
		if ln == nil {
			return ""
		}
		return ln.Addr().String()
	}
	return addresses{api: of(ls.api), container: of(ls.container), npm: of(ls.npm)}
}

// registryTLS is the registries' certificate, or nil for plain HTTP. The twin
// takes one and never makes one (docs/packages.md#reaching-it).
func (o options) registryTLS() (*tls.Config, error) {
	if o.registryCert == "" {
		return nil, nil //nolint:nilnil // http.Server's own word for plain HTTP
	}
	pair, err := tls.LoadX509KeyPair(o.registryCert, o.registryKey)
	if err != nil {
		return nil, fmt.Errorf("registry certificate: %w", err)
	}
	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}, nil
}

// origins is a server for each listener, the API's first. The API's requests may wait for
// a webhook, so they are interrupted; a registry has no grace either.
func (o options) origins(ls listeners, api http.Handler, t *twin.Twin, cert *tls.Config) []*command.Server {
	all := []*command.Server{{Listener: ls.api, Handler: api, Grace: 5 * time.Second, Interrupts: true}}
	if ls.container != nil {
		all = append(all, &command.Server{Listener: ls.container, Handler: container.New(t, o.containerURL), TLS: cert, Interrupts: true})
	}
	if ls.npm != nil {
		all = append(all, &command.Server{Listener: ls.npm, Handler: npm.New(t, o.npmURL), TLS: cert, Interrupts: true})
	}
	return all
}
