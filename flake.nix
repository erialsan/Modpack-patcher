{
  description = "CurseForge modpack patcher CLI & Fyne GUI (lwjgl3ify & GitHub mods)";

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

      fyneLinuxDeps =
        pkgs:
        with pkgs;
        [
          libGL
          libGLU
          libx11
          libxcursor
          libxrandr
          libxinerama
          libxi
          libxxf86vm
          wayland
          libxkbcommon
        ];

      fastStdenv =
        pkgs:
        if pkgs.stdenv.hostPlatform.isLinux then
          pkgs.stdenvAdapters.useMoldLinker pkgs.clangStdenv
        else
          pkgs.stdenv;

      mkCfpatch =
        pkgs:
        let
          isLinux = pkgs.stdenv.hostPlatform.isLinux;
          linuxDeps = pkgs.lib.optionals isLinux (fyneLinuxDeps pkgs);
          stdenv = fastStdenv pkgs;
          buildGoModule = pkgs.buildGoModule.override { inherit stdenv; };
        in
        buildGoModule {
          pname = "cfpatch";
          version = "0.2.0";
          src = pkgs.lib.fileset.toSource {
            root = ./.;
            fileset = pkgs.lib.fileset.unions [
              ./go.mod
              ./go.sum
              ./cmd
              ./internal
            ];
          };
          vendorHash = "sha256-Y4JIMb0zwQEbf0HejtLJQwk1OtOJDHayg3DJ/d93P8s=";

          env.CGO_ENABLED = 1;

          nativeBuildInputs = [
            pkgs.pkg-config
            pkgs.makeWrapper
          ] ++ pkgs.lib.optionals isLinux [
            pkgs.copyDesktopItems
          ];

          buildInputs = linuxDeps;

          desktopItems = pkgs.lib.optionals isLinux [
            (pkgs.makeDesktopItem {
              name = "cfpatch";
              desktopName = "cfpatch";
              genericName = "CurseForge Modpack Patcher";
              comment = "CurseForge Modpack パッチャー (lwjgl3ify & GitHub Mods)";
              exec = "cfpatch";
              terminal = false;
              categories = [ "Utility" ];
            })
          ];

          postInstall = ''
            wrapProgram "$out/bin/cfpatch" \
              --set-default CFPATCH_FONT "${pkgs.ipafont}/share/fonts/truetype/ipagp.ttf" \
              --set-default CFPATCH_MONO_FONT "${pkgs.ipafont}/share/fonts/truetype/ipag.ttf" \
              ${pkgs.lib.optionalString isLinux ''--prefix LD_LIBRARY_PATH : "${pkgs.lib.makeLibraryPath linuxDeps}"''}
          '';

          meta = with pkgs.lib; {
            description = "CurseForge modpack patcher CLI & Fyne GUI (lwjgl3ify & GitHub mods)";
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

      apps = forAllSystems (pkgs: {
        default = {
          type = "app";
          program = "${self.packages.${pkgs.stdenv.hostPlatform.system}.cfpatch}/bin/cfpatch";
          meta = self.packages.${pkgs.stdenv.hostPlatform.system}.cfpatch.meta;
        };
      });

      overlays.default = final: _prev: {
        cfpatch = mkCfpatch final;
      };

      devShells = forAllSystems (
        pkgs:
        let
          stdenv = fastStdenv pkgs;
          linuxDeps = pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux (fyneLinuxDeps pkgs);
        in
        {
          default = (pkgs.mkShell.override { inherit stdenv; }) {
            nativeBuildInputs = [
              pkgs.go
              pkgs.gopls
              pkgs.pkg-config
              pkgs.ipafont
            ] ++ pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [
              pkgs.xvfb-run
            ];

            buildInputs = linuxDeps;

            CGO_ENABLED = "1";
            CFPATCH_FONT = "${pkgs.ipafont}/share/fonts/truetype/ipagp.ttf";
            CFPATCH_MONO_FONT = "${pkgs.ipafont}/share/fonts/truetype/ipag.ttf";
          };
        }
      );
    };
}
