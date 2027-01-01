{
  lib,
  buildGoModule,
  git,
  makeWrapper,
  commitHash,
  commitDate,
}:

let
  # version.go is the only place that holds the version.
  versionLines = lib.filter (lib.hasInfix "Version = \"") (
    lib.splitString "\n" (lib.readFile ../version/version.go)
  );
  version = lib.head (builtins.match ".*\"(.*)\".*" (lib.head versionLines));
in
buildGoModule {
  pname = "tortuga";
  inherit version;

  src = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [
      ../go.mod
      ../go.sum
      ../cmd
      ../internal
      ../version
    ];
  };

  # Changes with go.mod. Set it to lib.fakeHash, build, and copy the hash after "got:".
  vendorHash = "sha256-XJfw2sPQGrqydDToRJpWtI3BrPSrh14qiCyNsAmN/ZU=";

  ldflags = [
    "-s"
    "-w"
    "-X github.com/benweidig/tortuga/v3/version.CommitHash=${commitHash}"
    "-X github.com/benweidig/tortuga/v3/version.CompileDate=${commitDate}"
  ];

  nativeBuildInputs = [ makeWrapper ];

  # The tests create repositories.
  nativeCheckInputs = [ git ];

  # An installed git comes first in PATH, this one is the fallback.
  postInstall = ''
    wrapProgram $out/bin/tt --suffix PATH : ${lib.makeBinPath [ git ]}
  '';

  meta = {
    description = "Fetch, rebase and push multiple Git repositories at once";
    homepage = "https://github.com/benweidig/tortuga";
    license = lib.licenses.mit;
    mainProgram = "tt";
  };
}
