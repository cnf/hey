# hey

A read-only terminal assistant for kitty + zsh. Ask about your last command's
output; get explanations back as text. `hey` never runs commands, sends no tools
to the model, and never writes to your shell.

## Build

```sh
devenv shell --no-tui -- bash -c 'go build -o hey .'
```

Put the `hey` binary somewhere on your `PATH`.

## kitty setup

Requires kitty's shell integration (on by default for zsh).

```conf
# kitty.conf
map ctrl+shift+a launch --type=overlay --stdin-source=@last_cmd_output hey
```

Press the key after a command; an overlay opens with that command's output as
context. Type questions at `hey>`; follow-ups keep the conversation. Empty line,
`exit`, or Ctrl-D closes it (the conversation is discarded). Ctrl-C stops the
current answer.

You can also pipe anything in yourself: `make 2>&1 | hey why did this fail`.

## Configuration

| Variable    | Default                                        |
|-------------|------------------------------------------------|
| `HEY_URL`   | `http://127.0.0.1:8888/v1/chat/completions`   |
| `HEY_MODEL` | `auto` (let Arbiter route)                     |

Each session sends a random `X-Session-Id` so Arbiter keeps follow-ups on the
same model.

Only the last 48 KiB of captured output is sent; ANSI escapes are stripped.
