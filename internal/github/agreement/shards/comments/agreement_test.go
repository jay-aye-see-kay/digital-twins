// Package comments is the agreement suite's shard "comments": the
// entities that name it (internal/github/agreement's shards.go), compared
// over GraphQL and REST in a process of their own (docs/api-agreement.md).
package comments

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/agreement"
)

func TestMain(m *testing.M) { agreement.Main(m, "comments") }

func TestBaseWorldAgrees(t *testing.T)             { agreement.BaseWorldAgrees(t) }
func TestAgreementUnderChange(t *testing.T)        { agreement.AgreementUnderChange(t) }
func TestAgreementAtTheSameClockTime(t *testing.T) { agreement.AgreementAtTheSameClockTime(t) }
func TestRESTVersionsAgree(t *testing.T)           { agreement.RESTVersionsAgree(t) }
