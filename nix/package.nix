{ lib, buildGoModule, version }:

buildGoModule {
  pname = "opencommerce-gateway";
  inherit version;
  src = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [ ../go.mod ../go.sum ../api ../benchmarks ../cmd ../internal ];
  };
  # Changes with go.sum, and with a new import of a module that is already
  # there: `nix build` says the new one.
  vendorHash = "sha256-qIhjTZ4pZg0Fp17O9BSpc6pYZ+VEgEOurLCGJ8whUcE=";
  subPackages = [ "cmd/gateway" ];
  env.CGO_ENABLED = 0;
  ldflags = [ "-s" "-w" "-X main.version=${version}" ];
  # The tests run in CI, which has what they need.
  doCheck = false;
  meta = {
    description = "Brazilian commerce search with field-level evidence, over MCP and REST";
    mainProgram = "gateway";
    platforms = lib.platforms.unix;
  };
}
