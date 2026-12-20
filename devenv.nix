{ pkgs, config, ... }:

{
  languages.go.enable = true;

  # zsh and man are here so the shell hook and man page lookups are tested
  # against the real programs.
  packages = [
    pkgs.golangci-lint
    pkgs.zsh
    pkgs.man
  ];

  # Keep Go's build cache inside the project.
  env.GOCACHE = "${config.devenv.state}/go-build";
}
