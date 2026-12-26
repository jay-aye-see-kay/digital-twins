package engine

import (
	"errors"
	"reflect"
	"testing"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// pushed is a payload that names blobs, which no domain has checked. The list of
// what a log names, and a log's load, are tested in internal/server.
type pushed []blob.Ref

func (pushed) EventType() eventlog.Type { return "pushed" }

func (p pushed) Blobs() []blob.Ref { return p }

// told is a payload that names none.
type told struct{}

func (told) EventType() eventlog.Type { return "told" }

func TestKeeperStoresInlineBlobs(t *testing.T) {
	t.Parallel()
	s, err := blob.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	k := keeper{s}
	small := blob.NewRef([]byte("config"))
	for _, p := range []eventlog.Payload{pushed{small}, told{}} {
		if err := k.Observe(eventlog.Event{Payload: p}); err != nil {
			t.Error(err)
		}
	}
	if got, err := s.Ref(small.Digest); err != nil || !reflect.DeepEqual(got, small) {
		t.Errorf("kept %+v, %v", got, err)
	}
	// Bytes that aren't the digest's can't get past a domain's Check. If they
	// did, the twin would break and not serve them.
	if err := k.Observe(eventlog.Event{Payload: pushed{{Digest: digest.FromString("a"), Size: 1, Data: []byte("b")}}}); !errors.Is(err, blob.ErrMismatch) {
		t.Errorf("wrong bytes: %v", err)
	}
}
