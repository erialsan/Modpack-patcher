{
  description = "CurseForge modpack patcher CLI (lwjgl3ify & GitHub mods)";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems =
        f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});

      mkCfpatch =
        pkgs:
        pkgs.buildGoModule {
          pname = "cfpatch";
          version = "0.1.0";
          src = pkgs.lib.cleanSource ./.;
          vendorHash = null;

          meta = with pkgs.lib; {
            description = "CurseForge modpack patcher CLI (lwjgl3ify & GitHub mods)";
            homepage = "https://github.com/erialsan/Modpack-patcher";
            mainProgram = "cfpatch";
            platforms = platforms.unix;
          };
        };
    in
    {
      packages = forAllSystems (
        pkgs: rec {
          cfpatch = mkCfpatch pkgs;
          default = cfpatch;
        }
      );

      overlays.default = final: _prev: {
        cfpatch = mkCfpatch final;
      };

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = [ pkgs.go ];
        };
      });
    };
}
