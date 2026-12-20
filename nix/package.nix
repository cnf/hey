{
  lib,
  buildGoModule,
  zsh,
  man,
  version ? "dev",
}:

buildGoModule {
  pname = "hey";
  inherit version;

  src = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [
      ../go.mod
      ../internal
      ../shell
      (lib.fileset.fileFilter (f: f.hasExt "go") ../.)
    ];
  };

  vendorHash = null; # no dependencies outside the standard library

  env.CGO_ENABLED = 0;
  ldflags = [
    "-s"
    "-w"
  ];

  # The shell-hook and man lookup tests run against a real zsh and man; they
  # skip without them. At runtime hey uses the user's own man (and manpath).
  nativeCheckInputs = [
    zsh
    man
  ];
  checkFlags = [ "-v" ];

  postInstall = ''
    install -Dm644 shell/hey.zsh $out/share/hey/hey.zsh
  '';

  meta = {
    description = "Read-only terminal LLM assistant for kitty + zsh";
    mainProgram = "hey";
    platforms = lib.platforms.unix;
  };
}
