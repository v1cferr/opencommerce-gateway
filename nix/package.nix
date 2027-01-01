{ lib, buildGoModule, version }:

buildGoModule {
  pname = "opencommerce-gateway";
  inherit version;
  src = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [ ../go.mod ../go.sum ../api ../benchmarks ../cmd ../internal ];
  };
  # Changes with go.sum: `nix build` says the new one.
  vendorHash = "sha256-cRLvsfedbXbOdI3BdOMIiEbzz1IARCy19xVe/tzAimU=";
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
