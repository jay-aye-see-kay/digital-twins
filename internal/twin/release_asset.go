package twin

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// CountAssetDownload records one download of a release's asset
// (docs/domain-releases.md#downloads): a write of the twin's own, as nobody
// is known to have followed the link, which moves no clock. Only for whoever
// holds the twin, as it sends the asset.
func (t *Twin) CountAssetDownload(repo string, asset int64) error {
	_, _, err := t.held.Do(write.Draft{Actor: orgdomain.HarnessActor, Payload: prdomain.ReleaseAssetDownloaded{Repo: repo, Asset: asset}})
	return err //nolint:wrapcheck // it names the event
}
