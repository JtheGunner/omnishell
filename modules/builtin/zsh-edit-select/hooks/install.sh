#!/bin/sh
# Configure the chosen terminals with the plugin's own installer, then record
# what was done so hooks/check.sh stays quiet until the choice or the plugin
# changes. The state is written only when the installer succeeds; a failing
# installer leaves it alone, so the next `apply` tries again.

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
installer="$plugin/assets/auto-install/install.sh"
if [ ! -f "$installer" ]; then
    echo "zsh-edit-select: installer not found at $installer" >&2
    exit 1
fi

commit=$(git -C "$plugin" rev-parse HEAD 2>/dev/null) || exit 1

bash "$installer" --local --mode integrate --non-interactive --terminals "$terminals" </dev/null || exit 1

printf '%s %s\n' "$commit" "$terminals" >"$OMNISHELL_CONFIG_DIR/zsh-edit-select.terminals"
