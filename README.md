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
map ctrl+shift+a launch --type=overlay --stdin-source=@last_cmd_output hey --window=@active-kitty-window-id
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

Every `hey` in the same kitty window sends the same `X-Session-Id`
(`hey-<kitty pid>-<window id>`), so Arbiter can treat them as one session.
`--window` tells the overlay which window it was opened from; without it, `hey`
uses `KITTY_WINDOW_ID`. Outside kitty the ID is random per run. Conversation
history is still per overlay; only the session ID is shared.

Only the last 48 KiB of captured output is sent; ANSI escapes are stripped.
