// SPDX-License-Identifier: AGPL-3.0-only

package messages

import (
	"context"
	"errors"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/types"
)

func groupInfoResult(err error) groupInfoFetcher {
	return func(context.Context, types.JID) (*types.GroupInfo, error) {
		if err != nil {
			return nil, err
		}
		return &types.GroupInfo{}, nil
	}
}

func TestDeleteChat_RemovesOnlyThatChat(t *testing.T) {
	sm, mock := newTestSessionManager(t)
	bob, carol := "bob@s.whatsapp.net", "carol@s.whatsapp.net"
	seedChat(t, sm, bob, Message{Id: "A", Timestamp: 10, Text: "one"}, Message{Id: "B", Timestamp: 20, Text: "two"})
	seedChat(t, sm, carol, Message{Id: "C", Timestamp: 5, Text: "other"})

	var sent []appstate.PatchInfo
	err := sm.deleteChat(context.Background(), pnJID("bob"), nil, func(_ context.Context, p appstate.PatchInfo) error {
		if n, _ := sm.db.CountMessages(bob); n != 2 {
			t.Error("local messages removed before WhatsApp accepted the request")
		}
		sent = append(sent, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || len(sent[0].Mutations) != 1 {
		t.Fatalf("sent = %+v, want one mutation", sent)
	}
	m := sent[0].Mutations[0]
	if m.Index[0] != appstate.IndexDeleteChat || m.Index[1] != bob || m.Index[2] != "0" {
		t.Errorf("index = %v", m.Index)
	}
	r := m.Value.GetDeleteChatAction().GetMessageRange()
	if r.GetLastMessageTimestamp() != 20 || len(r.GetMessages()) != 1 || r.GetMessages()[0].GetKey().GetID() != "B" {
		t.Errorf("message range = %v, want newest message B at 20", r)
	}

	if n, _ := sm.db.CountMessages(bob); n != 0 {
		t.Errorf("%d messages left", n)
	}
	if n, _ := sm.db.CountMessages(carol); n != 1 {
		t.Error("another chat lost its messages")
	}
	convs, _ := sm.db.GetConversations()
	if len(convs) != 1 || convs[0].JID != carol {
		t.Errorf("stored chats = %+v, want only carol", convs)
	}
	if sm.convByJID[bob] != nil || len(sm.priorityQueue) != 1 {
		t.Error("chat still listed in memory")
	}
	if len(mock.ChatLists) != 1 || len(mock.ChatLists[0]) != 1 {
		t.Errorf("chat list not refreshed: %+v", mock.ChatLists)
	}
}

func TestDeleteChat_SendFailureKeepsChat(t *testing.T) {
	sm, _ := newTestSessionManager(t)
	bob := "bob@s.whatsapp.net"
	seedChat(t, sm, bob, Message{Id: "A", Timestamp: 10, Text: "one"})
	fail := errors.New("offline")
	err := sm.deleteChat(context.Background(), pnJID("bob"), nil, func(context.Context, appstate.PatchInfo) error { return fail })
	if !errors.Is(err, fail) {
		t.Fatalf("err = %v, want %v", err, fail)
	}
	convs, _ := sm.db.GetConversations()
	if n, _ := sm.db.CountMessages(bob); n != 1 || len(convs) != 1 || sm.convByJID[bob] == nil {
		t.Error("chat removed although WhatsApp did not accept the request")
	}
}

func TestDeleteChat_KeepsMessageArrivingMeanwhile(t *testing.T) {
	sm, _ := newTestSessionManager(t)
	bob := "bob@s.whatsapp.net"
	seedChat(t, sm, bob, Message{Id: "A", Timestamp: 10, Text: "one"})
	err := sm.deleteChat(context.Background(), pnJID("bob"), nil, func(context.Context, appstate.PatchInfo) error {
		if _, err := sm.db.AddMessage(Message{Id: "NEW", ChatId: bob, Timestamp: 30, Text: "new"}); err != nil {
			t.Fatal(err)
		}
		sm.mu.Lock()
		defer sm.mu.Unlock()
		sm.priorityQueue.Update(sm.convByJID[bob], 30, false)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	msgs, _ := sm.db.GetMessages(bob)
	convs, _ := sm.db.GetConversations()
	if len(msgs) != 1 || msgs[0].Id != "NEW" || len(convs) != 1 || convs[0].LastMsgTime != 30 || sm.convByJID[bob] == nil {
		t.Errorf("messages = %+v, chats = %+v, want only the new message and its chat", msgs, convs)
	}
}

func TestDeleteChat_ActivityNewerThanStoredMessages(t *testing.T) {
	sm, _ := newTestSessionManager(t)
	bob := "bob@s.whatsapp.net"
	seedChat(t, sm, bob, Message{Id: "A", Timestamp: 10, Text: "one"})
	sm.priorityQueue.Update(sm.convByJID[bob], 50, false)
	err := sm.deleteChat(context.Background(), pnJID("bob"), nil, func(_ context.Context, p appstate.PatchInfo) error {
		r := p.Mutations[0].Value.GetDeleteChatAction().GetMessageRange()
		if r.GetLastMessageTimestamp() != 50 || len(r.GetMessages()) != 0 {
			t.Errorf("message range = %v, want 50 without a message", r)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if sm.convByJID[bob] != nil {
		t.Error("chat still listed")
	}
}

func TestDeleteChat_Group(t *testing.T) {
	other := errors.New("timeout")
	for _, tc := range []struct {
		name    string
		infoErr error
		want    error
	}{
		{"still a member", nil, ErrStillInGroup},
		{"membership unknown", other, other},
		{"left", whatsmeow.ErrNotInGroup, nil},
		{"group gone", whatsmeow.ErrGroupNotFound, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sm, _ := newTestSessionManager(t)
			chat := grpJID("g")
			seedChat(t, sm, chat.String(), Message{Id: "A", ContactId: "bob:3@s.whatsapp.net", Timestamp: 10, Text: "one"})
			sent := false
			err := sm.deleteChat(context.Background(), chat, groupInfoResult(tc.infoErr), func(_ context.Context, p appstate.PatchInfo) error {
				sent = true
				key := p.Mutations[0].Value.GetDeleteChatAction().GetMessageRange().GetMessages()[0].GetKey()
				if key.GetParticipant() != "bob@s.whatsapp.net" {
					t.Errorf("participant = %q", key.GetParticipant())
				}
				return nil
			})
			if !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			n, _ := sm.db.CountMessages(chat.String())
			if deleted := tc.want == nil; sent != deleted || (n == 0) != deleted {
				t.Errorf("sent = %v, messages left = %d, want deleted = %v", sent, n, deleted)
			}
		})
	}
}

func TestCmdDeleteChat_Refusals(t *testing.T) {
	bob := "bob@s.whatsapp.net"
	for _, params := range [][]string{nil, {"status@broadcast"}, {"nonsense"}, {bob}} { // bob: not connected
		sm, mock := newTestSessionManager(t)
		seedChat(t, sm, bob, Message{Id: "A", Timestamp: 10, Text: "one"})
		sm.execCommand(Command{Name: "delete-chat", Params: params})
		if len(mock.Errors)+len(mock.Texts) != 1 {
			t.Errorf("%v: errors = %v, texts = %v, want one message", params, mock.Errors, mock.Texts)
		}
		if n, _ := sm.db.CountMessages(bob); n != 1 {
			t.Errorf("%v: messages were removed", params)
		}
	}
}
