{
  description = "OpenCommerce Gateway";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      forAll = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = forAll (pkgs: {
        default = pkgs.callPackage ./nix/package.nix { version = self.shortRev or self.dirtyShortRev or "dev"; };
      });

      # A few tools that only read, for agents elsewhere: docs/REMOTE-MCP.md.
      nixosModules.remote = { pkgs, lib, ... }: {
        imports = [ ./nix/remote.nix ];
        services.opencommerce-gateway-remote.package = lib.mkDefault self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      };

      checks.x86_64-linux.remote = nixpkgs.legacyPackages.x86_64-linux.testers.runNixOSTest (import ./nix/remote-test.nix self);

      devShells = forAll (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [
            go
            sqlc
            goose
            golangci-lint
            govulncheck
            gitleaks
            markdownlint-cli2
            actionlint
            shellcheck
            zizmor
            syft
            postgresql_17
          ];
          # go.mod's toolchain directive is the source of truth: when it is
          # newer than this Go, the go command fetches that release and
          # verifies it against the checksum database.
          GOTOOLCHAIN = "auto";
        };
      });
    };
}
