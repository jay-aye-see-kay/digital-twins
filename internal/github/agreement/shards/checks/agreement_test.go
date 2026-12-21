// Package checks compares check suites, runs, rollups and required statuses
// across REST and GraphQL, and checks REST-only reads and API version agreement.
package checks

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/agreement"
)

func TestMain(m *testing.M) { agreement.Main(m, "checks") }

func TestBaseWorldAgrees(t *testing.T)             { agreement.BaseWorldAgrees(t) }
func TestAgreementUnderChange(t *testing.T)        { agreement.AgreementUnderChange(t) }
func TestAgreementAtTheSameClockTime(t *testing.T) { agreement.AgreementAtTheSameClockTime(t) }
func TestRESTVersionsAgree(t *testing.T)           { agreement.RESTVersionsAgree(t) }
