package story

import (
	"encoding/base64"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Contents API writes (card 111): one commit of one file on a branch that
// exists, made as GitHub's create-or-update-file-contents and delete-file
// make it, committed by the actor at the time of the write.

// CommitFile writes content to path on the branch, naming the file's blob
// SHA when it is already there, as a client must.
func (b *Branch) CommitFile(path, content, message string) *Branch {
	sha, _ := b.fileSHA(path)
	b.repo.w.emit(b.actor, prdomain.FileCommitted{
		Repo: b.repo.name, Branch: b.name, Path: path, SHA: sha, Message: message,
		ContentBase64: base64.StdEncoding.EncodeToString([]byte(content)),
	})
	return b
}

// DeleteFile deletes path from the branch, naming its blob SHA.
func (b *Branch) DeleteFile(path, message string) *Branch {
	sha, ok := b.fileSHA(path)
	if !ok {
		b.repo.w.failf("no file %s on %s of %s to delete", path, b.name, b.repo.name)
		return b
	}
	b.repo.w.emit(b.actor, prdomain.FileDeleted{Repo: b.repo.name, Branch: b.name, Path: path, SHA: sha, Message: message})
	return b
}

// CommitChanges is GraphQL's createCommitOnBranch: the files written (path,
// content pairs) and the paths deleted in one commit on the branch's tip,
// authored by the actor and committed by GitHub.
func (b *Branch) CommitChanges(headline string, writes []string, deletes ...string) *Branch {
	pd, ok := b.repo.w.replayed("commit on " + b.name + " of " + b.repo.name + " in")
	if !ok {
		return b
	}
	tip, ok := pd.Git(b.repo.name).Tip(b.name)
	if !ok {
		b.repo.w.failf("no branch %s of %s to commit on", b.name, b.repo.name)
		return b
	}
	p := prdomain.BranchCommitted{Repo: b.repo.name, Branch: b.name, ExpectedHeadID: tip.SHA, Headline: headline, Deletions: deletes}
	for i := 0; i+1 < len(writes); i += 2 {
		p.Additions = append(p.Additions, prdomain.File{Path: writes[i], ContentBase64: base64.StdEncoding.EncodeToString([]byte(writes[i+1]))})
	}
	b.repo.w.emit(b.actor, p)
	return b
}

// fileSHA is the blob SHA of path at the branch's tip, if it is there.
func (b *Branch) fileSHA(path string) (string, bool) {
	pd, ok := b.repo.w.replayed("write " + path + " on " + b.name + " of " + b.repo.name + " in")
	if !ok {
		return "", false
	}
	tip, ok := pd.Git(b.repo.name).Tip(b.name)
	if !ok {
		return "", false
	}
	content, ok := tip.Files[path]
	if !ok {
		return "", false
	}
	return gitmodel.BlobSHA(content), true
}
