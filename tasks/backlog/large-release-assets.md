# Release assets past 32 MiB

GitHub takes an asset of up to 2 GiB. The twin's upload ([assets](../../docs/domain-releases.md#assets)) is an API request, whose body is read whole before the twin is held, and capped at 32 MiB as every request's is (`control.MaxBody`); a larger one is refused by name. A consumer that publishes a real binary of 100 MB would need it.

What it takes: answer `repos/upload-release-asset` in two steps, as the registries take a layer (`origin.Run`): decide holding the twin (who may, the release, the name), stream the body into `blob.Store.Upload` without it, then take the twin again to append `release_asset_uploaded`. The route would leave the generated server, or the body cap would have an exception for it.

Also: an origin of its own for uploads (`-uploads-addr`, `-uploads-url`), for a client that has `uploads.github.com` written into it and doesn't follow `upload_url`.
