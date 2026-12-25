# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

_Last updated: 2026-12-25T15:24:24+00:00 (imports AGENTS.md, adds single-test commands and cross-file notes)_

The canonical agent contract is AGENTS.md, imported below. It holds the build commands, permissions, architecture, concurrency rules, storage, security and documentation rules. Change rules there, not here; this file holds only what AGENTS.md does not cover.

@AGENTS.md

## Extra commands

```bash
go test -race -count=1 -run TestCommandHintsCoverRegistry .    # one test, root package (TUI)
go test -race -count=1 -run TestIncomingRevoke ./messages      # one group, backend
.github/scripts/check-spdx.sh                                  # SPDX headers; CI fails without them on new Go files
```

CI runs the suite on Go 1.26 and 1.27 with `GOTOOLCHAIN=local`, so do not use features newer than Go 1.26. The release workflow does not run tests. A tag containing `-` (for example `v1.6.0-rc1`) is published as a pre-release.

## Cross-file notes

- **Two paths from UI to backend.** Commands and plain text go through `CommandChannel` to `runManager`. Confirmed attachments do not: `ui_attach.go` and the clipboard paste confirmation in `ui_overlay.go` call `SendAttachment` and `SendClipboardImage` (`messages/cmd_media.go`) directly. These take the receiver explicitly, so a chat switch cannot redirect a file, and do their work in a goroutine that ends in `uploadMedia`.
- **UI state is global.** The root package shares one `ctx *AppContext` (`app_context.go`) plus the overlay variables in `ui_overlay.go` (`pages`, `overlayName`, `overlayFocus`). Tests that replace them must restore them afterwards; `ui_attach_test.go` shows the pattern.
- **Overlays share one slot.** The help window and the attachment picker both use `overlayName`. Check `overlayOpen()` before opening another window, and close with `closeOverlay` so focus returns to the right widget.
