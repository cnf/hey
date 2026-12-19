{
  description = "hey: a read-only terminal LLM assistant for kitty + zsh";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { self, nixpkgs }:
    let
      inherit (nixpkgs) lib;
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems = f: lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});

      shortRev = self.shortRev or self.dirtyShortRev or "unknown";
      date = self.lastModifiedDate or null;
      version = "git-${shortRev}" + lib.optionalString (date != null) "-${builtins.substring 0 8 date}";
    in
    {
      packages = forAllSystems (pkgs: rec {
        hey = pkgs.callPackage ./nix/package.nix { inherit version; };
        default = hey;
      });

      overlays.default = final: _prev: {
        hey = final.callPackage ./nix/package.nix { inherit version; };
      };

      homeManagerModules.default = import ./nix/hm-module.nix self;
      homeModules.default = self.homeManagerModules.default;

      formatter = forAllSystems (pkgs: pkgs.nixfmt);
    };
}
