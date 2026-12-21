// Package checks is the agreement suite's shard "checks": its check run
// entities are compared over REST pending a GraphQL counterpart.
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
