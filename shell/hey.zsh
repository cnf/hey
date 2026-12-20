# hey.zsh: zsh integration for `hey`. Source it from ~/.zshrc.
#
# Everywhere: `hey` is aliased to `noglob hey`, so `hey what is this?` works
# without zsh treating the `?` as a glob.
#
# Inside kitty, it also records the last command line, its exit status and
# directory. It writes one file, $XDG_RUNTIME_DIR/hey/<kitty pid>-<window id>
# (falling back to $TMPDIR or /tmp), and runs nothing else per command. hey
# only reads that file. Commands that run hey itself are not recorded, so a
# typed `hey ...` asks about the command before it.
#
# File format: v2 NUL status NUL cwd NUL command NUL expanded. An empty status
# means the command is still running; "expanded" is the command with aliases
# expanded (hey uses it to find the program's man page).

(( ${+aliases[hey]} )) || alias hey='noglob hey'

[[ -n $KITTY_PID && -n $KITTY_WINDOW_ID ]] || return 0

typeset -g _hey_state="${XDG_RUNTIME_DIR:-${TMPDIR:-/tmp}}/hey/${KITTY_PID}-${KITTY_WINDOW_ID}"
typeset -g _hey_cmd='' _hey_exp='' _hey_cwd=''
typeset -gi _hey_ran=0

mkdir -p -m 700 -- "${_hey_state:h}" 2>/dev/null || return 0
# A new shell in the same window starts with no last command.
: >| "$_hey_state" 2>/dev/null

_hey_write() {
  print -rn -- "v2"$'\0'"$1"$'\0'"$_hey_cwd"$'\0'"$_hey_cmd"$'\0'"$_hey_exp" >| "$_hey_state"
} 2>/dev/null

_hey_preexec() {
  # Don't record hey itself: it asks about the command before it. (Q) drops
  # quoting, so \hey and 'hey' count too.
  local -a words=(${(Q)${(z)3}})
  [[ $words[1] == noglob ]] && shift words
  [[ ${words[1]:t} == hey ]] && return
  # $1 is the line as typed (empty when history is off); $3 the full text with
  # aliases expanded.
  _hey_cmd=${1:-$3} _hey_exp=$3 _hey_cwd=$PWD _hey_ran=1
  _hey_write ''
}

_hey_precmd() {
  local st=$?
  (( _hey_ran )) || return 0 # blank Enter or hey: keep the previous command
  _hey_ran=0
  _hey_write $st
}

autoload -Uz add-zsh-hook
add-zsh-hook preexec _hey_preexec
add-zsh-hook precmd _hey_precmd
