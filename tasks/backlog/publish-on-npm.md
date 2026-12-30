# The binaries on npm

> A TypeScript project could have a twin as a development dependency, with no download of its own.

Left out of [413](../ready/413-no-more-events.md). [The review bot's tests](../../examples/review-bot/bot.test.ts) need a binary's path today.

- One package for each twin, with the binary of each platform in an optional dependency (`os`, `cpu`), as esbuild does.
- To decide: who owns the name, and whether [a release](../../docs/releasing.md) publishes it.
