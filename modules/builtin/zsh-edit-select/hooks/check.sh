#!/bin/sh
# Exit 0 when the terminals chosen in the module options are already set up for
# the current plugin clone, 1 when hooks/install.sh has to run. With no terminal
# chosen there is nothing to configure.
#
# The state is one line in $OMNISHELL_CONFIG_DIR/zsh-edit-select.terminals:
# "<commit of the clone> <comma separated terminals>".

terminals=""
add() {
    if [ "$2" = "true" ]; then
        terminals="${terminals:+$terminals,}$1"
    fi
}

add ghostty "$OMNISHELL_OPT_TERMINAL_GHOSTTY"
add kitty "$OMNISHELL_OPT_TERMINAL_KITTY"
add alacritty "$OMNISHELL_OPT_TERMINAL_ALACRITTY"
add wezterm "$OMNISHELL_OPT_TERMINAL_WEZTERM"
add foot "$OMNISHELL_OPT_TERMINAL_FOOT"
add konsole "$OMNISHELL_OPT_TERMINAL_KONSOLE"
add iterm2 "$OMNISHELL_OPT_TERMINAL_ITERM2"
add vscode "$OMNISHELL_OPT_TERMINAL_VSCODE"
add windows-terminal "$OMNISHELL_OPT_TERMINAL_WINDOWS_TERMINAL"

[ -z "$terminals" ] && exit 0

plugin="$OMNISHELL_VENDOR_DIR/zsh-edit-select"
commit=$(git -C "$plugin" rev-parse HEAD 2>/dev/null) || exit 1

state="$OMNISHELL_CONFIG_DIR/zsh-edit-select.terminals"
[ "$(cat "$state" 2>/dev/null)" = "$commit $terminals" ]
