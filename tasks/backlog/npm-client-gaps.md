# What npm's own client and its readers lack in the twin

From running npm 11.19.1 and the requests of npm's own pages against the example world ([card 344](../done/344-package-year-end.md)). The whole list is [`npm.txt`](../../cmd/npm-twin/testdata/npm.txt). In the order a consumer meets them, with the card of [npm cards](npm-cards.md) that has each, if one does:

1. **Search** (12): a dashboard that finds its packages by `maintainer:` or by text has nothing to begin from.
2. **`npm audit signatures`, and `--provenance`** (11): many release jobs end with the first.
3. **`npm profile get`** (14): release tools ask it whether to ask for a code before they publish. That is remembered of theirs, and none was run here.
4. **`npm unpublish`** (16), **`npm owner`, `access`, `team` and `org`** (13), **`npm token`** (15), **`npm stage`** and **`trust`** (9, 10).
5. **`npm audit`**: carded nowhere. Its advisories are GitHub's data, and an empty answer would say that a package is safe. A harness could tell them.
6. **A browser's `OPTIONS`** (Q44): one request to each origin, with no account, would settle what it answers. Until then a page can't send an `If-None-Match` or a token.
7. **Compression**: npm's answers say `Vary: accept-encoding`, and the twin sends them as they are, whoever takes gzip. Nobody's data is wrong by it; a consumer that counts bytes, or has a bug with gzip, isn't tested.
8. **A 429, a 503 and a slow or stale answer** (17): neither origin can be told to fail yet, and a backend that polls has to live through them.
