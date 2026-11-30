# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Rigdepot Authors

# The terminal demo in README.md: plan, sync, status and uninstall with the
# real rgd, against the example resources in this repository on GitHub.
#
# Render it with VHS (https://github.com/charmbracelet/vhs) and rgd on PATH:
#
#   cd docs/assets && vhs demo.tape
#
# It writes demo.gif here (committed) and demo.mp4, for posting elsewhere
# (ignored by Git). Everything runs in a throwaway home directory: the shell
# below points HOME at a new temporary directory and clears every variable that
# would lead rgd to the AI tools' real configuration, so the AI tools of the
# computer that renders it are never touched.

Output demo.gif
Output demo.mp4

Set Shell "bash"
Set FontFamily "Menlo"
Set FontSize 16
Set LineHeight 1.25
Set Width 1200
Set Height 720
Set Padding 24
Set Theme "GitHub Dark"
Set TypingSpeed 20ms
Set Framerate 24
Set PlaybackSpeed 1.0
Set CursorBlink false

Hide
Type "unset CLAUDE_CONFIG_DIR CODEX_HOME OPENCODE_CONFIG OPENCODE_CONFIG_DIR OPENCODE_CONFIG_CONTENT XDG_CONFIG_HOME XDG_DATA_HOME XDG_STATE_HOME XDG_CACHE_HOME RGD_BASE_URL" Enter
Type "export HOME=$(mktemp -d) LANG=en_US.UTF-8 PS1='\[\e[1;32m\]$\[\e[0m\] ' && mkdir -p ~/.claude ~/.codex ~/.config/opencode && cd ~" Enter
# Fetch the repository once, so that the recording does not wait for the network.
Type "rgd sync --repo https://github.com/code2rich/rigdepot --dir examples/resources --plan >/dev/null" Enter
Wait@90s /\$\s*$/
Type "clear" Enter
Show

Sleep 300ms
Type "rgd sync --repo https://github.com/code2rich/rigdepot --dir examples/resources --plan"
Sleep 400ms
Enter
Wait+Screen@30s /Run "rgd sync/
Sleep 4.5s

Hide
Type "clear" Enter
Show
Type "rgd sync --repo https://github.com/code2rich/rigdepot --dir examples/resources --yes-global"
Sleep 300ms
Enter
Wait+Screen@30s /To undo everything/
Sleep 2.5s

Hide
Type "clear" Enter
Show
Type "rgd status"
Sleep 300ms
Enter
Wait+Screen@30s /mcp\.rgd-jira · jira · OpenCode/
Sleep 2.5s

Hide
Type "clear" Enter
Show
Type "rgd uninstall"
Sleep 300ms
Enter
Wait+Screen@30s /Deleted ~\/\.rigdepot/
Sleep 3s
