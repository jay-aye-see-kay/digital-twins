package graphql

import (
	"errors"
	"fmt"
	"slices"

	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Sentinel errors, wrapped by the errors a resolver returns so a test can
// tell them apart. The response carries GitHub's own text and type.
var (
	// ErrNotFound is wrapped by NOT_FOUND errors: nothing there, or nothing
	// the viewer may see.
	ErrNotFound = errors.New("not found")
	// ErrForbidden is wrapped by FORBIDDEN errors.
	ErrForbidden = errors.New("forbidden")
	// ErrPagination is wrapped by errors in a connection's arguments.
	ErrPagination = errors.New("invalid pagination arguments")
	// ErrUnexpected is wrapped when the projection holds a value the twin
	// can't express in GitHub's schema: a bug, never answered with a default.
	ErrUnexpected = errors.New("unexpected value")
	// ErrArgument is wrapped by errors in other arguments.
	ErrArgument = errors.New("invalid argument")
	// ErrRateLimited is wrapped by a field's RATE_LIMITED error: a
	// scripted limit (faults.InApp), not the query's budget.
	ErrRateLimited = errors.New("rate limited")
	// ErrScripted is wrapped by the error a graphql_error rule puts at a field.
	ErrScripted = errors.New("scripted error")
)

// extType is the key gqlgen carries an error's type under, in its extensions;
// the POST transport moves it to the top level (see writeResponse).
const extType = "type"

// GitHub's error types, the top-level "type" of an execution error (observed
// 2026-11-29; see docs/domain.md "Error shapes").
const (
	typeNotFound                = "NOT_FOUND"
	typeForbidden               = "FORBIDDEN"
	typeExcessivePagination     = "EXCESSIVE_PAGINATION"
	typeInvalidPagination       = "INVALID_PAGINATION"
	typeMissingPaginationBounds = "MISSING_PAGINATION_BOUNDARIES"
	typeInvalidCursorArguments  = "INVALID_CURSOR_ARGUMENTS"
	typeArgumentError           = "ARGUMENT_ERROR"
	typeArgumentLimit           = "ARGUMENT_LIMIT"
	typeRateLimited             = "RATE_LIMITED"
)

// newError is an execution error with GitHub's type (empty for the few
// errors GitHub sends without one). The path and locations are added by
// gqlgen from the field being resolved.
func newError(cause error, typ, format string, args ...any) *gqlerror.Error {
	e := &gqlerror.Error{Err: cause, Message: fmt.Sprintf(format, args...)}
	if typ != "" {
		e.Extensions = map[string]any{extType: typ}
	}
	return e
}

// ownFault is an error as it is if it is one of GitHub's (newError), and else a fault of the
// twin's own, which fails the whole request (faultIn).
func ownFault(err error) error {
	if _, github := errors.AsType[*gqlerror.Error](err); err == nil || github {
		return err
	}
	if !errors.Is(err, projection.ErrFault) {
		err = fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	return &gqlerror.Error{Err: err, Message: err.Error()}
}

// faultIn is the first fault of the twin's own in an answer, as the query has its fields, or nil.
func faultIn(errs gqlerror.List) error {
	for _, e := range slices.SortedStableFunc(slices.Values(errs), compareErrors) {
		if errors.Is(e, projection.ErrFault) {
			return e.Err
		}
	}
	return nil
}

func notFound(format string, args ...any) *gqlerror.Error {
	return newError(ErrNotFound, typeNotFound, format, args...)
}

func forbidden(format string, args ...any) *gqlerror.Error {
	return newError(ErrForbidden, typeForbidden, format, args...)
}
