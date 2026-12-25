// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"github.com/nightwolf2908/cotorra/messages"
	"github.com/rivo/tview"
)

// deleteChatOverlay is the overlay name of the confirmation.
const deleteChatOverlay = "delete-chat"

// confirmDeleteChat asks before deleting the open chat. Cancel has the focus,
// so Enter alone never deletes. UI goroutine only.
func confirmDeleteChat() {
	if overlayOpen() {
		return
	}
	chat := ctx.CurrentReceiver
	if chat.Id == "" || chat.Id == messages.STATUSSUFFIX {
		PrintText("Open the chat you want to delete.")
		return
	}
	if ctx.pasteInProgress || ctx.pastedImage != nil {
		PrintText("Finish or discard the clipboard paste first.")
		return
	}
	name := chat.Name
	if name == "" {
		name = chat.Id
	}
	modal := tview.NewModal().
		SetText("Delete the chat with " + attachmentLabel(name) + "?\n\n" +
			"It is deleted here, on your phone and on your other linked devices. " +
			"Other people keep their copy. This cannot be undone.").
		AddButtons([]string{"Cancel", "Delete"}).
		SetDoneFunc(func(_ int, label string) {
			closeOverlay()
			if label != "Delete" {
				return
			}
			if ctx.CurrentReceiver.Id == chat.Id {
				closeDisplayedChat()
			}
			PrintText("Deleting the chat with " + attachmentLabel(name) + "...")
			ctx.SessionManager.CommandChannel <- messages.Command{Name: "delete-chat", Params: []string{chat.Id}}
		})
	overlayFocus = ctx.TextInput
	overlayName = deleteChatOverlay
	pages.AddPage(deleteChatOverlay, modal, true, true)
	ctx.App.SetFocus(modal)
}

// closeDisplayedChat returns the message pane to the welcome screen, so text
// typed next is not sent to the chat that was open.
func closeDisplayedChat() {
	ctx.CurrentReceiver = messages.Chat{}
	ctx.CurRegions = nil
	renderedChat = ""
	ctx.TextView.Clear()
	ctx.TextView.SetTitle("")
	PrintHelp()
}
