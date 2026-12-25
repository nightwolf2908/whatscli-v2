// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/nightwolf2908/cotorra/messages"
	"github.com/rivo/tview"
)

func TestDeleteChatConfirmation(t *testing.T) {
	oldCtx, oldPages, oldFocus, oldName, oldRendered := ctx, pages, overlayFocus, overlayName, renderedChat
	t.Cleanup(func() {
		ctx, pages, overlayFocus, overlayName, renderedChat = oldCtx, oldPages, oldFocus, oldName, oldRendered
	})
	const id = "123@s.whatsapp.net"
	for _, tc := range []struct {
		name    string
		keys    []tcell.Key
		deleted bool
	}{
		{"enter alone cancels", []tcell.Key{tcell.KeyEnter}, false},
		{"escape cancels", []tcell.Key{tcell.KeyEscape}, false},
		{"tab then enter deletes", []tcell.Key{tcell.KeyTab, tcell.KeyEnter}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sm := &messages.SessionManager{CommandChannel: make(chan messages.Command, 1)}
			input := tview.NewInputField().SetText("/delete-chat " + "other@s.whatsapp.net")
			ctx = &AppContext{App: tview.NewApplication(), TextInput: input, TextView: tview.NewTextView(),
				SessionManager: sm, CurrentReceiver: messages.Chat{Id: id, Name: "Ana"}}
			overlayName = ""
			pages = tview.NewPages().AddPage("main", input, true, true)
			ctx.App.SetRoot(pages, true)

			EnterCommand(tcell.KeyEnter)
			if !overlayOpen() || len(sm.CommandChannel) != 0 {
				t.Fatal("typed command must ask first")
			}
			for _, k := range tc.keys {
				if ev := globalKeys(tcell.NewEventKey(k, 0, tcell.ModNone)); ev != nil {
					pages.InputHandler()(ev, func(p tview.Primitive) { ctx.App.SetFocus(p) })
				}
			}
			if overlayOpen() || ctx.App.GetFocus() != input {
				t.Error("confirmation not closed or focus not restored")
			}
			if !tc.deleted {
				if len(sm.CommandChannel) != 0 || ctx.CurrentReceiver.Id != id {
					t.Error("cancel must not delete or close the chat")
				}
				return
			}
			if len(sm.CommandChannel) != 1 {
				t.Fatal("no delete command sent")
			}
			if c := <-sm.CommandChannel; c.Name != "delete-chat" || len(c.Params) != 1 || c.Params[0] != id {
				t.Errorf("command = %+v, want delete-chat for the open chat", c)
			}
			if ctx.CurrentReceiver.Id != "" {
				t.Error("deleted chat is still open")
			}
		})
	}
}
