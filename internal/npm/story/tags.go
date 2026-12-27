package story

import "github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"

// Tag puts a dist-tag on a version, as npm dist-tag add does.
func (w *World) Tag(by, name, tag, version string) *World {
	return w.Do(by, pkgdomain.DistTagSet{Package: name, Tag: tag, Version: version})
}

// Untag takes a dist-tag off, as npm dist-tag rm does.
func (w *World) Untag(by, name, tag string) *World {
	return w.Do(by, pkgdomain.DistTagRemoved{Package: name, Tag: tag})
}

// Deprecate says a message of versions, as npm deprecate does of those in a range. "" undoes
// it.
func (w *World) Deprecate(by, name, message string, versions ...string) *World {
	said := make(map[string]string, len(versions))
	for _, v := range versions {
		said[v] = message
	}
	return w.Do(by, pkgdomain.VersionsDeprecated{Package: name, Versions: said})
}
