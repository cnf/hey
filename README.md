# hey

A read-only terminal assistant for kitty + zsh. Ask about your last command's
output; get explanations back as text. `hey` never runs commands for the model,
and never writes to your shell; the model's only tool reads man pages.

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
  url = "http://127.0.0.1:8080/v1/chat/completions";      # HEY_URL, required
  # apiKeyFile = "/run/secrets/hey-api-key";              # HEY_API_KEY_FILE
  # notes.dir = "${config.xdg.configHome}/man";           # HEY_NOTES_DIR
  # kitty.key = "ctrl+shift+a";
};
```

This installs `hey`, sources the zsh hook (`programs.zsh`) and adds the kitty
key binding (`programs.kitty`). The zsh and kitty parts only take effect if
home-manager manages zsh and kitty; otherwise use the manual steps below with
the paths from `nix build`: `result/bin/hey` and `result/share/hey/hey.zsh`.
The options (`model`, `url`, …) reach both the hotkey and `hey` typed at the
prompt; after a `home-manager switch`, open a new shell to pick them up.

Without home-manager: `nix profile install .#hey`, or add
`overlays.default` and use `pkgs.hey`.

## Build (development)

```sh
devenv shell --no-tui -- bash -c 'go build -o hey .'
```

Put the `hey` binary somewhere on your `PATH` and set `HEY_URL` (see
Configuration).

## kitty setup

Requires kitty's shell integration (on by default for zsh).

```conf
# kitty.conf
map ctrl+shift+a launch --type=window --location=vsplit --hold --stdin-source=@last_cmd_output --env=HEY_URL=http://127.0.0.1:8080/v1/chat/completions hey --window=@active-kitty-window-id
```

`--location=vsplit` opens hey in a pane beside the shell, so you can run a
suggested command on the other side while the chat stays open, and `--hold`
keeps the pane (and its answer) on screen after hey exits: a shell runs below
it. Close the pane with Ctrl-Shift-W when you are done with it. Use
`--type=overlay` instead if you prefer the old full-window overlay that
disappears on exit (home-manager: `programs.hey.kitty.type = "overlay"`).

The pane gets kitty's environment, not your shell's, so pass `HEY_URL` (and any
other settings) with `--env` as above; the home-manager module does this for
you.

Press the key after a command; hey opens with that command's output as
context. Type questions at `hey>`; follow-ups keep the conversation. Empty line,
`exit`, or Ctrl-D ends hey (the conversation is discarded; with `--hold` the
pane then shows a shell). Ctrl-C stops the current answer. You can paste a
multi-line block (an error, a stack trace) at the `hey>` prompt: it is sent as
one question.

You can also pipe anything in yourself: `make 2>&1 | hey why did this fail`.

## Typing hey at the prompt

With the zsh hook loaded you can also just type the question after a command:

```
$ make
...error...
$ hey what does that error mean?
```

The hook aliases `hey` to `noglob hey`, so the `?` isn't taken as a glob, and it
doesn't record `hey` itself as the last command. An apostrophe still starts a
shell quote, so write `whats`, or quote the question. The answer is followed by
a `hey>` prompt for follow-ups; an empty line returns to the shell.

To see the output, `hey` asks kitty for it with
`kitten @ get-text --self --extent last_non_empty_output` (the most recent
output that isn't empty, so not `hey`'s own). That needs kitty remote control,
which is off by default. The smallest setting that works:

```conf
# kitty.conf
allow_remote_control password
remote_control_password "" get-text
```

This lets programs running inside kitty read window text without a password,
and nothing else. Note that it covers every kitty window, not just the one hey
runs in. If remote control isn't enabled, `hey` still answers, without the
output, and says why. The hotkey works without any of this.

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

## Man pages

When the hook has recorded a command, `hey` looks up its man page and sends the
first 4 KiB (name, synopsis, start of the description) with your first
question. It finds the program behind wrappers and prefixes (`sudo -E make` →
`make`, `FOO=1 cargo build` → `cargo-build`, then `cargo`) and uses the
alias-expanded command line, so `ll` finds `ls`. It shows what it used:

```
(command: git rebase -i HEAD~3)
(using man git-rebase)
```

If there is no page it says so, to you and to the model. `hey` only ever runs
`man -P cat -- <name>` with a validated name; it never runs `<command> --help`.
It uses your `man` and manpath, so pages in your own man directories are found
when `MANPATH` (or `man`'s config) includes them in kitty's environment.

When the excerpt isn't enough, the model can read more with its one tool,
`get_manpage`: a whole page (up to 24 KiB, then a list of its sections) or a
single section such as `OPTIONS` or `EXAMPLES`, for this or any other command.
Each lookup shows a line like `(reading man git-rebase: OPTIONS)`. The tool runs
the same fixed `man` call; the model picks which page to read, never what runs.
It can use the tool at most three times per question.

## Your own man pages (notes)

If you keep personal man pages, e.g. `~/.config/man/manum/git.um` read with
`man um git`, point `hey` at them:

```sh
export HEY_NOTES_DIR="$HOME/.config/man"   # holds man<section>/ subdirectories
export HEY_NOTES_SECTION=um                # the default
```

or with home-manager:
`programs.hey.notes.dir = "${config.xdg.configHome}/man";`.

`hey` then looks up your page for the last command too (`git rebase` tries your
`git-rebase`, then `git`), sends it before the system page, and shows
`(using your notes on git)`. A command with only a notes page, like your own
`hydrabus`, works as well. The model can read notes pages with `get_manpage`
(`source: "notes"`). This reads the directory directly with
`man -M <dir> -s <section>`, so it doesn't depend on `MANPATH` or `MANSECT`
reaching the kitty overlay.

## Configuration

| Variable            | Default                                        |
|---------------------|------------------------------------------------|
| `HEY_URL`           | none; required, the full endpoint URL          |
| `HEY_MODEL`         | `auto` (let Arbiter route)                     |
| `HEY_API_KEY_FILE`  | unset: no token sent                           |
| `HEY_API_KEY`       | unset: no token sent                           |
| `HEY_NOTES_DIR`     | unset: no notes pages                          |
| `HEY_NOTES_SECTION` | `um`                                           |
| `HEY_SHOW_MODEL`    | unset (off): `1`/`true`/`yes`/`on` shows it    |
| `HEY_REDACT`        | on; `0` turns secret redaction off             |
| `HEY_ONESHOT`       | unset (off): `1` answers one question and exits|
| `HEY_MARKDOWN`      | on; `0` sends no markdown and prints replies raw |

With `HEY_SHOW_MODEL=1` (or `programs.hey.showModel = true;`), each answer is
followed by a dim line with the model that actually replied, as the server
reported it — useful behind a router that may pick a different model than you
asked for:

```
(model: groq/llama-3.1-8b-instant)
```

If the server doesn't say, the line reads `(model: not reported by the
server)`. With tool calls, the line appears once, after the final answer.

With `HEY_ONESHOT=1` (or `programs.hey.oneshot = true;`), `hey` answers one
question and exits instead of staying at the `hey>` prompt. The question comes
from the command line (`hey why did it fail`) or, when none is given, one line
from the terminal (`make 2>&1 | hey`). Handy for scripts or a key binding that
should print an answer and go.

### Markdown rendering

Replies are rendered as light markdown while they stream: fenced code blocks
(dimmed, indented), inline code (cyan), bold, italic, bullets, quotes, links
(text plus a dimmed URL) and horizontal rules. Nothing else is touched, and
the model is asked for light markdown (no tables or headings) when rendering
is on. The conversation history keeps the model's raw text, so follow-ups are
unaffected.

Set `HEY_MARKDOWN=0` (or `programs.hey.markdown = false;`) for plain output,
e.g. when a script captures the answer.

## Images

Two separate things:

**Attach an image to a question** — send it to a vision model through the
endpoint:

```sh
hey -i ~/plot.png what is wrong with this plot?
hey what does @file:~/shot.png show?
```

`-i` can be repeated; `@file:PATH` in the question does the same. The image is
sent as an OpenAI-style `image_url` content part (a `data:` URL, PNG/JPEG/GIF/
WebP, up to 5 MiB) in the first message only. The model also gets the file
path, so it can refer to the file. Nothing is shown in your terminal for this.

**Show an image in the terminal** — the model can call `show_image` with a
PNG path (and an optional caption) while it explains, and it appears where the
cursor is, via kitty's graphics protocol:

```
(reading …)       ← model's own words
(caption text)
(showing plot.png)
```

Only PNG files inside your home directory are shown, up to 5 MiB, and only
inside kitty. The tool is offered only when hey runs in kitty. The model does
not see the image; you do.

`HEY_URL` is the chat/completions endpoint itself, with scheme and path, e.g.
`http://127.0.0.1:8080/v1/chat/completions`. `hey` stops with a message saying
what's wrong if it's unset, has no `http://`/`https://`, or has no path.

### Secret redaction

Before anything is sent to the endpoint, `hey` masks secret-looking values in
the command line, the output, your questions and tool results: `Authorization`
and `X-API-Key` headers, `Bearer` tokens, `password=`/`token=`/`"client_secret":`
style keys and values, `--password`-style flags, `user:password@` in URLs, PEM
private key blocks, and common token formats (AWS, GitHub, OpenAI/Anthropic,
Stripe, Google, Slack, GitLab, npm, JWTs). Masked values read `[REDACTED]`, and
a dim `(redacted N secret-looking values before sending)` line tells you when
it happened. Your own terminal still shows everything as typed.

It is pattern-based, so it is a safety net, not a guarantee: an unusual secret
format gets through. The way to be sure is not to put secrets in terminal
commands. `HEY_REDACT=0` (or `programs.hey.redact = false;`) turns it off if it
hides something you need the model to see.

### API keys

A local Arbiter needs no key. For an endpoint that does, put the token in a
file only you can read and point `HEY_API_KEY_FILE` at it; `hey` sends it as
`Authorization: Bearer <token>`:

```sh
install -Dm 600 /dev/null ~/.config/hey/api-key && $EDITOR ~/.config/hey/api-key
export HEY_API_KEY_FILE="$HOME/.config/hey/api-key"
```

With home-manager, set `programs.hey.apiKeyFile = "/run/secrets/hey-api-key";`
(a string, so the key never lands in the Nix store; sops-nix or agenix work
well). `HEY_API_KEY` takes the token directly, for quick tests; setting both is
an error. `hey` warns if the file is readable by others, or if the token would
go unencrypted over `http://` to anything but this machine.

Every `hey` in the same kitty window sends the same `X-Session-Id`
(`hey-<kitty pid>-<window id>`), so Arbiter can treat them as one session.
`--window` tells the overlay which window it was opened from; without it, `hey`
uses `KITTY_WINDOW_ID`. Outside kitty the ID is random per run. Conversation
history is still per overlay; only the session ID is shared.

Only the last 48 KiB of captured output is sent; ANSI escapes are stripped.
