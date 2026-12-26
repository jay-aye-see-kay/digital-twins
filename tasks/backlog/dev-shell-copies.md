# The dev shell copies the checkout

> Every `nix develop` in a checkout with changed files copies the whole tree into the Nix store.

About 180 MB each time. On 2026-12-27 it had filled a 40 GB disk with some 185 copies, 35 GB, after a day of several worktrees (found by card 302). `nix store delete` of the old ones frees it.

Copying `flake.nix` and `flake.lock` to a directory of their own and running `nix develop path:<that directory> -c ...` from the worktree copies nothing, and the shell is the same: its hook uses the working directory. Options: keep the flake in a directory of its own in the repository, so that `nix develop ./nix` copies only that; or a script that does it. The release and image workflows and the docs name the flake too.
