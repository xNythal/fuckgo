
# Capture stderr so fuckgo can distinguish permission failures from typos.
typeset -g FUCKGO_STDERR_FILE="${TMPDIR:-/tmp}/fuckgo-stderr.$$.log"
typeset -g FUCKGO_STDERR_FD
typeset -g FUCKGO_LAST_COMMAND=""

autoload -Uz add-zsh-hook

fuckgo_capture_stderr() {
  [[ "${1%%[[:space:]]*}" == "fuck" ]] && return

  FUCKGO_LAST_COMMAND="$1"
  : >| "$FUCKGO_STDERR_FILE"

  exec {FUCKGO_STDERR_FD}>&2
  exec 2> "$FUCKGO_STDERR_FILE"
}

fuckgo_restore_stderr() {
  [[ -z "$FUCKGO_STDERR_FD" ]] && return

  exec 2>&$FUCKGO_STDERR_FD
  exec {FUCKGO_STDERR_FD}>&-
  FUCKGO_STDERR_FD=""

  if [[ -s "$FUCKGO_STDERR_FILE" ]]; then
    cat "$FUCKGO_STDERR_FILE" >&2
  fi
}

add-zsh-hook preexec fuckgo_capture_stderr
add-zsh-hook precmd fuckgo_restore_stderr

fuck() {
  local exit_status=$?
  local command="$FUCKGO_LAST_COMMAND"
  local output
  local fuckgo_status
  local suggestion

  fuckgo_restore_stderr

  output=$(command fuckgo \
    --command "$command" \
    --stderr "$(<"$FUCKGO_STDERR_FILE")" \
    --status "$exit_status" \
    --shell zsh)

  fuckgo_status=$?
  if (( fuckgo_status != 0 )); then
    return "$fuckgo_status"
  fi

  suggestion="${output#suggestion: }"

  if [[ -n "$suggestion" && "$suggestion" != "$output" ]]; then
    FUCKGO_LAST_COMMAND="$suggestion"
    builtin eval -- "$suggestion"
    return $?
  fi

  [[ -n "$output" ]] && print -r -- "$output"
}
