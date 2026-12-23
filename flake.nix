{
  description = "Development tools for the GitHub digital twin";

  # nixpkgs-unstable, pinned by flake.lock. Update deliberately with
  # `nix flake update`, and roll back by reverting flake.lock. After an update,
  # re-pin gh (ghPin in cmd/github-twin/gh_test.go) and npm (Pin in
  # internal/github/registry/npm/npmtest), see docs/tools-and-shipping.md.
  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { nixpkgs, ... }:
    let
      systems = [
        "aarch64-darwin"
        "x86_64-darwin"
        "aarch64-linux"
        "x86_64-linux"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      # Every tool development and capture work uses. mise is only the task
      # runner (mise.toml); it installs nothing.
      #
      # The twin itself is a single binary that finds its runtime dependencies
      # (git) on PATH and degrades without them (docs/tools-and-shipping.md). Shipping it
      # as a Nix package, with its dependencies bundled, is an idea, not a
      # plan: nothing here builds the twin.
      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [
            go
            golangci-lint
            gh
            git
            jq
            nodejs # with npm, a consumer the npm registry is tested against
            curl
            openssl
            shellcheck
            mise
            oxfmt
          ];
          # -trimpath keeps a checkout's directory out of Go's cache keys, so a
          # new git worktree reuses what another has built. nix develop gives
          # every shell a new TMPDIR, which t.TempDir reads, so Go would never
          # reuse a test result of a package that calls it: one per checkout
          # instead (docs/tools-and-shipping.md#how-the-checks-run).
          shellHook = ''
            export GOFLAGS="-trimpath''${GOFLAGS:+ $GOFLAGS}"
            TMPDIR="/tmp/digital-twins-$(pwd -P | cksum | cut -d' ' -f1)"
            export TMPDIR
            mkdir -p "$TMPDIR"
          '';
        };
      });
    };
}
