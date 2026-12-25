// SPDX-License-Identifier: AGPL-3.0-only

package messages

// delete_chat.go: delete a whole chat from the user's own devices. WhatsApp
// syncs this as app state, like "Delete for me"; other people keep their copy.
// The request goes to WhatsApp first and the local rows are removed only after
// it was accepted, so a failure never leaves the two sides different.

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

// ErrStillInGroup is returned when deleting the chat of a group the user has
// not left.
var ErrStillInGroup = errors.New("leave the group before deleting its chat")

// appStateSender is client.SendAppState; a seam so tests need no connection.
type appStateSender func(ctx context.Context, patch appstate.PatchInfo) error

// cmdDeleteChat deletes the chat given by its ID. The UI asks for confirmation
// before it sends this command (ui_delete_chat.go).
func cmdDeleteChat(sm *SessionManager, client *whatsmeow.Client, cmdName string, params []string) {
	if !checkParam(params, 1) {
		sm.printCommandUsage(cmdName, "[chat-id]")
		return
	}
	chat, err := types.ParseJID(params[0])
	if err != nil || chat.User == "" || !isHistoryChatServer(chat.Server) {
		sm.uiHandler.PrintError(fmt.Errorf("not a chat that can be deleted: %q", params[0]))
		return
	}

	// The UI closed the chat when the user confirmed.
	sm.mu.Lock()
	if sm.currentReceiver == params[0] {
		sm.currentReceiver = ""
		sm.viewAnchor = 0
	}
	sm.mu.Unlock()

	if client == nil || !client.IsConnected() {
		sm.uiHandler.PrintError(errors.New("chat not deleted: not connected to WhatsApp"))
		return
	}
	go func() {
		client := sm.getClient()
		if client == nil {
			sm.uiHandler.PrintError(errors.New("chat not deleted: not connected to WhatsApp"))
			return
		}
		fetch := sm.groupInfoOverride
		if fetch == nil {
			fetch = client.GetGroupInfo
		}
		if err := sm.deleteChat(sm.rootContext(), chat, fetch, client.SendAppState); err != nil {
			sm.uiHandler.PrintError(fmt.Errorf("chat not deleted: %w", err))
			return
		}
		sm.showStatus(sm.refreshTarget(chat.String()), "Chat deleted.")
	}()
}

// deleteChat asks WhatsApp to delete chat on the user's devices and then
// removes it locally. Messages that arrive meanwhile are kept.
func (sm *SessionManager) deleteChat(ctx context.Context, chat types.JID, fetch groupInfoFetcher, send appStateSender) error {
	if chat.Server == types.GroupServer {
		// WhatsApp only offers to delete a group chat after leaving it.
		_, err := fetch(ctx, chat)
		if err == nil {
			return ErrStillInGroup
		}
		if !errors.Is(err, whatsmeow.ErrNotInGroup) && !errors.Is(err, whatsmeow.ErrGroupNotFound) {
			return fmt.Errorf("check group membership: %w", err)
		}
	}

	chatID := chat.String()
	upTo, key, err := sm.deleteRange(chat)
	if err != nil {
		return err
	}
	// deleteMedia is false: media already saved on the phone stays there.
	if err := send(ctx, appstate.BuildDeleteChat(chat, time.Unix(upTo, 0), key, false)); err != nil {
		return err
	}
	return sm.removeChat(chatID, upTo)
}

// deleteRange returns the time up to which chat is deleted and the key of the
// message at that time. The key is nil when the chat's last activity is not a
// stored message.
func (sm *SessionManager) deleteRange(chat types.JID) (int64, *waCommon.MessageKey, error) {
	latest, found, err := sm.db.GetLatestMessage(chat.String())
	if err != nil {
		return 0, nil, err
	}
	var upTo int64
	sm.mu.RLock()
	if conv := sm.convByJID[chat.String()]; conv != nil {
		upTo = conv.LastMsgTime
	}
	sm.mu.RUnlock()

	if !found || int64(latest.Timestamp) < upTo {
		if upTo == 0 {
			upTo = time.Now().Unix()
		}
		return upTo, nil, nil
	}
	key := &waCommon.MessageKey{
		RemoteJID: proto.String(chat.String()),
		FromMe:    proto.Bool(latest.FromMe),
		ID:        proto.String(latest.Id),
	}
	if chat.Server == types.GroupServer && !latest.FromMe {
		if sender, err := types.ParseJID(latest.ContactId); err == nil {
			key.Participant = proto.String(sender.ToNonAD().String())
		}
	}
	return int64(latest.Timestamp), key, nil
}

// removeChat deletes the stored messages of a chat up to a time and drops it
// from the chat list, unless something newer arrived. DB writes happen outside
// sm.mu.
func (sm *SessionManager) removeChat(chatID string, upTo int64) error {
	if err := sm.db.DeleteChat(chatID, upTo); err != nil {
		return err
	}

	var kept *Conversation
	sm.mu.Lock()
	if conv := sm.convByJID[chatID]; conv != nil {
		if conv.LastMsgTime > upTo {
			c := *conv
			kept = &c
		} else {
			heap.Remove(&sm.priorityQueue, conv.Index)
			delete(sm.convByJID, chatID)
		}
	}
	safeList := sm.snapshotPQ()
	sm.mu.Unlock()

	if kept != nil {
		if err := sm.db.UpsertConversation(*kept); err != nil {
			return fmt.Errorf("upsert conversation: %w", err)
		}
	}
	sm.uiHandler.UpdateChatList(safeList)
	return nil
}
