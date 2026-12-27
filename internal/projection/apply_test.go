package projection_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

type rang struct{ Bell string }

func (rang) EventType() eventlog.Type { return "rang" }

type opened struct{}

func (opened) EventType() eventlog.Type { return "opened" }

func TestOnTakesItsOwnPayload(t *testing.T) {
	t.Parallel()
	heard := ""
	h := projection.On(func(_ context.Context, _ *sql.Tx, _ eventlog.Event, p rang) error {
		heard = p.Bell
		return nil
	})
	if err := h(t.Context(), nil, eventlog.Event{Payload: rang{"front"}}); err != nil || heard != "front" {
		t.Errorf("%q, %v", heard, err)
	}
	if err := h(t.Context(), nil, eventlog.Event{Payload: opened{}}); !errors.Is(err, projection.ErrPayload) {
		t.Errorf("another's payload: %v", err)
	}
}

func TestScanTime(t *testing.T) {
	t.Parallel()
	want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var got time.Time
	if err := projection.ScanTime(&got).Scan(projection.FormatTime(want)); err != nil || !got.Equal(want) {
		t.Errorf("%s, %v", got, err)
	}
	if err := projection.ScanTime(&got).Scan(int64(1)); !errors.Is(err, projection.ErrDatabase) {
		t.Errorf("a number: %v", err)
	}
	if err := projection.ScanTime(&got).Scan("noon"); err == nil {
		t.Error("noon is a time")
	}
}
