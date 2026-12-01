{
  description = "sql-no-more: a lazysql fork with its own vim editor and key handling";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];

      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});

      # "dev-" keeps the version out of semver on purpose: the built-in update
      # check only runs for release versions and would point at upstream.
      version = "dev-${self.shortRev or self.dirtyShortRev or "unknown"}";

      mkPackage = pkgs: pkgs.callPackage ./nix/package.nix { inherit version; };
    in
    {
      packages = forAllSystems (pkgs: rec {
        sql-no-more = mkPackage pkgs;
        default = sql-no-more;
      });

      # Use it as an overlay to get pkgs.sql-no-more:
      #   nixpkgs.overlays = [ inputs.sql-no-more.overlays.default ];
      overlays.default = final: _prev: {
        sql-no-more = mkPackage final;
      };

      apps = forAllSystems (pkgs: {
        default = {
          type = "app";
          program = "${self.packages.${pkgs.stdenv.hostPlatform.system}.sql-no-more}/bin/sql-no-more";
        };

        # Recomputes nix/vendor-hash after go.mod or go.sum changed.
        update-vendor-hash = {
          type = "app";
          program = "${
            pkgs.writeShellApplication {
              name = "update-vendor-hash";
              runtimeInputs = [
                pkgs.git
                pkgs.gnused
                pkgs.nix
              ];
              text = builtins.readFile ./nix/update-vendor-hash.sh;
            }
          }/bin/update-vendor-hash";
        };
      });

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = [
            pkgs.go
            pkgs.gopls
            pkgs.golangci-lint
            pkgs.delve
          ]
          ++ pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [
            pkgs.wl-clipboard
            pkgs.xclip
          ];
        };
      });
    };
}
