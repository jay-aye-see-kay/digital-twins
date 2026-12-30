// Command reviewer is a pull request reviewer to copy: a GitHub App that hears
// of everything by its webhook, holds a merge with a check and a review thread,
// lets it go, and merges when it is asked. Its judgement is a rule (an added
// TODO blocks) where yours has a model. Package app is the App, and this is what
// runs it. Both use Go's standard library and GitHub's public API alone.
//
// # Run it against the twin
//
// From the root of the digital-twins repository, in its dev shell (nix develop),
// with ports 8080 and 8181 free. In one terminal, the twin, on a world with this
// App registered and installed on the private repository acme/ledger
// (docs/base-world.md#app-reviewer):
//
//	go run ./cmd/github-twin --clock-run --seed-file internal/world/stories/app-reviewer.jsonl
//
// In a second, the App, with the key and the webhook secret it is registered with
// there. It reviews the pull request that is open already, says "ready", and
// then says what it does:
//
//	go run ./cmd/app-key reviewer > /tmp/reviewer.pem
//	REVIEWER_WEBHOOK_SECRET=fake-webhook-secret go run ./examples/reviewer \
//		--api http://127.0.0.1:8080 --app fake-client-reviewer --key /tmp/reviewer.pem \
//		-webhook-url http://127.0.0.1:8181/webhook
//
// In a third, the people. Owen, who owns acme, requires the App's check, an
// approval and every thread resolved, of admins too:
//
//	API=http://127.0.0.1:8080
//	LEDGER=$API/repos/acme/ledger
//	APP=$(curl -s -H 'Authorization: Bearer fake-token-owen' $API/apps/reviewer | jq .id)
//	curl -s -X PUT -H 'Authorization: Bearer fake-token-owen' $LEDGER/branches/main/protection -d '{
//	  "required_status_checks": {"strict": false, "checks": [{"context": "review", "app_id": '$APP'}]},
//	  "required_pull_request_reviews": {"required_approving_review_count": 1, "dismiss_stale_reviews": true},
//	  "required_conversation_resolution": true, "enforce_admins": true, "restrictions": null}' | jq .url
//
// The App works after it has answered, so to see what it did, note where the
// twin's log is, do something, and wait for the event that ends the App's work:
//
//	note() { SEQ=$(curl -s $API/_twin/status | jq .seq); }
//	until_event() { curl -s $API/_twin/webhooks/wait -d '{"until":{"type":"'$1'","after":'$SEQ'},"timeout":60}' | jq -c .event.payload; }
//
// Alice opens a pull request with a TODO in it. The App blocks it, and bob's
// merge is refused:
//
//	DIR=$(mktemp -d) && git clone -q http://x-access-token:fake-token-alice@127.0.0.1:8080/acme/ledger.git $DIR && cd $DIR
//	git config user.name Alice && git config user.email alice@example.com && git switch -q -c fees
//	printf 'package ledger\n\n// Fee is 1%%. TODO: agree how to round it.\nfunc Fee(cents int) int { return cents / 100 }\n' > fees.go
//	git add fees.go && git commit -q -m 'Charge a fee' && git push -q origin fees
//	note
//	curl -s -H 'Authorization: Bearer fake-token-alice' $LEDGER/pulls -d '{"title":"Charge a fee","head":"fees","base":"main"}' | jq .number
//	until_event check_run_updated
//	curl -s -H 'Authorization: Bearer fake-token-bob' $LEDGER/issues/2/comments | jq -r '.[].body'
//	curl -s -X PUT -H 'Authorization: Bearer fake-token-bob' $LEDGER/pulls/2/merge | jq -r .message
//
// She settles it, the App lets it go, and bob asks for the merge:
//
//	sed -i.bak 's/ TODO.*/ It is rounded down./' fees.go
//	note
//	git commit -q -m 'Round down' fees.go && git push -q origin fees
//	until_event check_run_updated
//	note
//	curl -s -H 'Authorization: Bearer fake-token-bob' $LEDGER/issues/2/comments -d '{"body":"/merge"}' | jq .id
//	until_event issue_comment_edited
//	curl -s -H 'Authorization: Bearer fake-token-bob' $LEDGER/pulls/2 | jq '.merged, .merged_by.login'
//
// Each delivery, and what the App answered, is at $API/_twin/webhooks. Stop both
// with an interrupt. To see it recover, stop the App alone, push, and start it
// again.
//
// # Run it on GitHub
//
// Register a GitHub App with these permissions: Checks, Contents and Pull requests
// read and write, Issues read. Subscribe it to Pull request, Pull request review
// thread and Issue comment; its own checks' events come by themselves. Give it a
// webhook secret, install it, and start this with its client ID, its key and the
// secret. GitHub has to reach -webhook-url, so on your own machine that is a
// tunnel's address, and --listen where the tunnel leads. Contents: write is for an
// approval that counts, for resolving threads and for merging.
package main

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/examples/reviewer/app"
)

// ErrSettings means the App wasn't told something that it needs.
var ErrSettings = errors.New("settings")

// secretEnv has the webhook's secret: a flag would show it to whoever lists the
// machine's processes.
const secretEnv = "REVIEWER_WEBHOOK_SECRET"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], slog.New(slog.NewTextHandler(os.Stderr, nil)))
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "reviewer:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, log *slog.Logger) error {
	flags := flag.NewFlagSet("reviewer", flag.ContinueOnError)
	api := flags.String("api", "https://api.github.com", "GitHub's API, or a twin's address")
	issuer := flags.String("app", "", "the App's client ID, or its ID")
	keyFile := flags.String("key", "", "file with the App's private key (PEM)")
	hook := flags.String("webhook-url", "http://127.0.0.1:8181/webhook", "where GitHub sends the App's deliveries; set at GitHub too, if it isn't")
	listen := flags.String("listen", "", "address to listen on (default the webhook URL's host and port)")
	every := flags.Duration("catch-up", 10*time.Minute, "how often to look for what was missed, besides at the start")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: %w", ErrSettings, err)
	}
	hookURL, err := url.Parse(*hook)
	secret := os.Getenv(secretEnv)
	if err != nil || hookURL.Path == "" || *issuer == "" || *keyFile == "" || secret == "" || *every <= 0 {
		return fmt.Errorf("%w: needs --app, --key, a --webhook-url with a path, and the webhook's secret in %s", ErrSettings, secretEnv)
	}
	if *listen == "" {
		*listen = hookURL.Host
	}
	key, err := readKey(*keyFile)
	if err != nil {
		return err
	}
	a, err := app.New(ctx, app.Settings{API: *api, Issuer: *issuer, Key: key, Secret: secret, Background: true, Now: time.Now, Log: log})
	if err != nil {
		return fmt.Errorf("start: %w", err)
	}
	mux := http.NewServeMux()
	mux.Handle("POST "+hookURL.Path, a)
	return serve(ctx, a, mux, *listen, *hook, *every, log)
}

// serve runs the App until ctx ends, and then lets it finish what it has taken.
func serve(ctx context.Context, a *app.App, handler http.Handler, listen, hook string, every time.Duration, log *slog.Logger) error {
	l, err := new(net.ListenConfig).Listen(ctx, "tcp", listen)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(l) }()
	var work sync.WaitGroup
	whole := context.WithoutCancel(ctx)
	work.Go(func() { a.Work(whole) })

	// Listening comes first: what these ask for comes over the webhook.
	if err := a.PointWebhook(ctx, hook); err != nil {
		log.Error("the webhook's URL", "error", err)
	}
	look := func() {
		if err := a.CatchUp(ctx); err != nil {
			log.Error("catching up", "error", err)
		}
	}
	look()
	log.Info("ready", "webhook", hook)
	again := time.NewTicker(every)
	defer again.Stop()
	for {
		select {
		case <-again.C:
			look()
			continue
		case err = <-served:
		case <-ctx.Done():
			err = srv.Shutdown(whole)
		}
		a.Close()
		work.Wait()
		if err != nil {
			return fmt.Errorf("serve: %w", err)
		}
		return nil
	}
}

// readKey reads a private key as GitHub hands an App's out (PKCS #1).
func readKey(file string) (*rsa.PrivateKey, error) {
	data, err := os.ReadFile(file) //nolint:gosec // G304: the file the App's operator names
	if err != nil {
		return nil, fmt.Errorf("the App's key: %w", err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("%w: %s isn't PEM", ErrSettings, file)
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("the App's key: %w", err)
	}
	return key, nil
}
