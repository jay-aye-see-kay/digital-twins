package twin

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// CountAssetDownload records one download of a release's asset
// (docs/domain-releases.md#downloads): an event of the twin's own, as nobody
// is known to have followed the link, which moves no clock. Only for whoever
// holds the twin, as it sends the asset.
func (t *Twin) CountAssetDownload(repo string, asset int64) error {
	_, err := t.held.Append(eventlog.Draft{Actor: orgdomain.HarnessActor, Payload: prdomain.ReleaseAssetDownloaded{Repo: repo, Asset: asset}})
	return err //nolint:wrapcheck // it names the event
}
