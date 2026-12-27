{
  description = "Frontier Indexer API development environment";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { nixpkgs, ... }:
    {
      devShells =
        nixpkgs.lib.genAttrs
          [
            "x86_64-linux"
            "aarch64-linux"
            "aarch64-darwin"
          ]
          (
            system:
            let
              pkgs = nixpkgs.legacyPackages.${system};
            in
            {
              # mkShell supplies the native C toolchain for Go's race detector.
              default = pkgs.mkShell {
                packages = [
                  pkgs.go
                  pkgs.just
                ];
                GOTOOLCHAIN = "local";
              };
            }
          );
    };
}
