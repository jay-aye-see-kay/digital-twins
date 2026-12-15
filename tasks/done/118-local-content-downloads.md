# 118: Local content downloads

Exercise archive redirects and raw links as a client would, without contacting another host.

## Outcome

Tarballs, zipballs and raw files use local downloads and check access on the second hop without another core charge. Archive redirects pin the commit. Tests forbid outbound requests and compare downloaded bytes, modes, permissions and behaviour across ref changes. Canonical URL replay remains separate. See [contents](../../docs/domain-git.md#contents) for limitations; archive bytes have not been compared with codeload.
