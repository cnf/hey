{ pkgs, config, ... }:

{
  languages.go.enable = true;

  # zsh is here to test shell/hey.zsh against a real zsh.
  packages = [ pkgs.golangci-lint pkgs.zsh ];

  # Keep Go's build cache inside the project.
  env.GOCACHE = "${config.devenv.state}/go-build";
}
