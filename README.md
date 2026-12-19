# hey

A read-only terminal assistant for kitty + zsh. Ask about your last command's
output; get explanations back as text. `hey` never runs commands, sends no tools
to the model, and never writes to your shell.

## Install with Nix (home-manager)

```nix
# flake inputs
hey.url = "git+file:///home/you/Documents/Projects/kittllm"; # or wherever it lives
hey.inputs.nixpkgs.follows = "nixpkgs";

# home-manager config
imports = [ inputs.hey.homeManagerModules.default ];
programs.hey = {
  enable = true;
  # model = "auto";                                       # HEY_MODEL
  # url = "http://127.0.0.1:8888/v1/chat/completions";    # HEY_URL
  # kitty.key = "ctrl+shift+a";
};
```

This installs `hey`, sources the zsh hook (`programs.zsh`) and adds the kitty
key binding (`programs.kitty`). The zsh and kitty parts only take effect if
home-manager manages zsh and kitty; otherwise use the manual steps below with
the paths from `nix build`: `result/bin/hey` and `result/share/hey/hey.zsh`.

Without home-manager: `nix profile install .#hey`, or add
`overlays.default` and use `pkgs.hey`.

## Build (development)

```sh
devenv shell --no-tui -- bash -c 'go build -o hey .'
```

Put the `hey` binary somewhere on your `PATH`.

## kitty setup

Requires kitty's shell integration (on by default for zsh).

```conf
# kitty.conf
map ctrl+shift+a launch --type=overlay --stdin-source=@last_cmd_output hey --window=@active-kitty-window-id
```

Press the key after a command; an overlay opens with that command's output as
context. Type questions at `hey>`; follow-ups keep the conversation. Empty line,
`exit`, or Ctrl-D closes it (the conversation is discarded). Ctrl-C stops the
current answer.

You can also pipe anything in yourself: `make 2>&1 | hey why did this fail`.

## zsh setup (optional, recommended)

```sh
# ~/.zshrc
source /path/to/hey/shell/hey.zsh
```

With the hook, `hey` also knows the last command line, its exit status and the
directory it ran in, so "explain that error" gets the command that produced it.
The hook only does anything inside kitty. On every command it writes one small
file, `$XDG_RUNTIME_DIR/hey/<kitty pid>-<window id>`, which `hey` reads; it
runs nothing else. Without the hook, `hey` works as before with output only.

## Configuration

| Variable    | Default                                        |
|-------------|------------------------------------------------|
| `HEY_URL`   | `http://127.0.0.1:8888/v1/chat/completions`   |
| `HEY_MODEL` | `auto` (let Arbiter route)                     |

Every `hey` in the same kitty window sends the same `X-Session-Id`
(`hey-<kitty pid>-<window id>`), so Arbiter can treat them as one session.
`--window` tells the overlay which window it was opened from; without it, `hey`
uses `KITTY_WINDOW_ID`. Outside kitty the ID is random per run. Conversation
history is still per overlay; only the session ID is shared.

Only the last 48 KiB of captured output is sent; ANSI escapes are stripped.
