package twin

import (
	"bytes"
	"errors"
	"reflect"
	"testing"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// pushed is a payload that names blobs, before a domain of the twin's has one
// (card 201).
type pushed []blob.Ref

func (pushed) EventType() eventlog.Type { return "pushed" }

func (p pushed) Blobs() []blob.Ref { return p }

func TestNamedBlobs(t *testing.T) {
	t.Parallel()
	small, large := blob.NewRef([]byte("config")), blob.NewRef(bytes.Repeat([]byte("l"), blob.InlineMax+1))
	later := blob.NewRef([]byte("later"))
	got := namedBlobs([]eventlog.Event{
		{Payload: orgdomain.UserCreated{Login: "alice"}}, {Payload: pushed{large, small}}, {Payload: pushed{small}},
	}, []eventlog.Event{{Payload: pushed{later, large}}})
	if want := []blob.Ref{large, small, later}; !reflect.DeepEqual(got, want) {
		t.Errorf("%d blobs, want each once, where it is first named", len(got))
	}
}

func TestKeeperStoresInlineBlobs(t *testing.T) {
	t.Parallel()
	s, err := blob.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	k := keeper{s}
	small := blob.NewRef([]byte("config"))
	for _, p := range []eventlog.Payload{pushed{small}, orgdomain.UserCreated{Login: "alice"}} {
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
