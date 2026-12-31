{
  description = "Fetch, rebase and push multiple Git repositories at once";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.11";

  outputs =
    { self, nixpkgs }:
    let
      inherit (nixpkgs) lib;

      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "aarch64-darwin"
      ];
      forAllSystems = f: lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});

      # Turns 20261231160854 into 2026-12-31T16:08:54Z.
      formatDate =
        date:
        let
          part = start: length: lib.substring start length date;
        in
        "${part 0 4}-${part 4 2}-${part 6 2}T${part 8 2}:${part 10 2}:${part 12 2}Z";
    in
    {
      packages = forAllSystems (pkgs: rec {
        tortuga = pkgs.callPackage ./packaging/package.nix {
          commitHash = self.shortRev or self.dirtyShortRev or "nix";
          commitDate = formatDate self.lastModifiedDate;
        };
        default = tortuga;
      });

      # Building the package also runs the tests.
      checks = forAllSystems (pkgs: {
        tortuga = self.packages.${pkgs.stdenv.hostPlatform.system}.tortuga;
      });

      formatter = forAllSystems (pkgs: pkgs.nixfmt-tree);
    };
}
