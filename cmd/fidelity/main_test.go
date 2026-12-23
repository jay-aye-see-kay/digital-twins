package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/scope"
)

func TestGraphQLCoverageCommand(t *testing.T) {
	// The command, like the other fidelity commands, runs from the repo root.
	t.Chdir(filepath.Join("..", ".."))
	t.Setenv("MILESTONE", "2")
	var out bytes.Buffer
	if err := run(context.Background(), []string{"graphql-coverage"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "milestone 2:") || !strings.Contains(out.String(), "unrecorded GraphQL coordinates") {
		t.Fatal(out.String())
	}
	t.Setenv("MILESTONE", strconv.Itoa(scope.Milestones+1))
	if err := run(context.Background(), []string{"graphql-coverage"}, &out); !errors.Is(err, errUsage) {
		t.Fatalf("invalid milestone: %v", err)
	}
}
