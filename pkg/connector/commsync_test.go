// mautrix-whatsapp - A Matrix-WhatsApp puppeting bridge.
// Copyright (C) 2026 CommSync
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package connector

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2/bridgeconfig"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"
)

// The tests use the standard library only, so the patch adds no module.

func isTrue(t *testing.T, v bool, msg string) {
	t.Helper()
	if !v {
		t.Errorf("want true: %s", msg)
	}
}

func isFalse(t *testing.T, v bool, msg string) {
	t.Helper()
	if v {
		t.Errorf("want false: %s", msg)
	}
}

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func isErr(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Errorf("want an error")
	}
}

func equal[T comparable](t *testing.T, want, got T, msg string) {
	t.Helper()
	if want != got {
		t.Errorf("%s: want %v, got %v", msg, want, got)
	}
}

func TestForceMessageStatusEvents(t *testing.T) {
	off := &bridgeconfig.Config{}
	isTrue(t, forceMessageStatusEvents(off), "off changes")
	isTrue(t, off.Matrix.MessageStatusEvents, "off is now on")

	on := &bridgeconfig.Config{}
	on.Matrix.MessageStatusEvents = true
	isFalse(t, forceMessageStatusEvents(on), "on does not change")
	isTrue(t, on.Matrix.MessageStatusEvents, "on stays on")

	isFalse(t, forceMessageStatusEvents(nil), "nil")
}

func TestForceKeepOnBadCredentials(t *testing.T) {
	on := &bridgeconfig.BridgeConfig{}
	on.CleanupOnLogout.Enabled = true
	on.CleanupOnLogout.Manual.Private = bridgeconfig.CleanupActionDelete
	on.CleanupOnLogout.BadCredentials.Private = bridgeconfig.CleanupActionDelete
	on.CleanupOnLogout.BadCredentials.SharedHasUsers = bridgeconfig.CleanupActionKick
	isTrue(t, forceKeepOnBadCredentials(on), "a bad_credentials action changes")
	isTrue(t, on.CleanupOnLogout.Enabled, "the cleanup stays on")
	equal(t, bridgeconfig.CleanupActionDelete, on.CleanupOnLogout.Manual.Private, "the manual action stays")
	equal(t, bridgeconfig.CleanupActionNothing, on.CleanupOnLogout.BadCredentials.Private, "private is now nothing")
	equal(t, bridgeconfig.CleanupActionNothing, on.CleanupOnLogout.BadCredentials.SharedHasUsers, "shared_has_users is now nothing")

	kept := &bridgeconfig.BridgeConfig{}
	kept.CleanupOnLogout.BadCredentials.Private = bridgeconfig.CleanupActionNothing
	isFalse(t, forceKeepOnBadCredentials(kept), "nothing does not change")

	isFalse(t, forceKeepOnBadCredentials(nil), "nil")
}

type fakeMessageStore struct {
	messages map[id.EventID]*database.Message
	logins   map[networkid.UserLoginID]*database.UserLogin
	err      error
}

func (s *fakeMessageStore) GetPartByMXID(_ context.Context, mxid id.EventID) (*database.Message, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.messages[mxid], nil
}

func (s *fakeMessageStore) GetLoginByID(_ context.Context, loginID networkid.UserLoginID) (*database.UserLogin, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.logins[loginID], nil
}

func TestCommSyncMessageDelivered(t *testing.T) {
	ctx := context.Background()
	const owner = id.UserID("@cs-owner:example.com")
	const other = id.UserID("@cs-other:example.com")
	sentAt := time.UnixMilli(1_765_000_000_000)
	store := &fakeMessageStore{
		messages: map[id.EventID]*database.Message{
			"$sent": {
				ID: "12025550100@s.whatsapp.net:3EB0A1", MXID: "$sent", SenderMXID: owner, Timestamp: sentAt,
				Room: networkid.PortalKey{ID: "12025550101@s.whatsapp.net", Receiver: "12025550100"},
			},
			"$group": {
				ID: "120363001@g.us:3EB0A2", MXID: "$group", SenderMXID: owner, Timestamp: sentAt,
				Room: networkid.PortalKey{ID: "120363001@g.us"},
			},
			"$no-remote-id": {
				MXID: "$no-remote-id", SenderMXID: owner,
				Room: networkid.PortalKey{ID: "12025550101@s.whatsapp.net", Receiver: "12025550100"},
			},
			"$foreign-portal": {
				ID: "12025550199@s.whatsapp.net:3EB0A3", MXID: "$foreign-portal", SenderMXID: owner,
				Room: networkid.PortalKey{ID: "12025550101@s.whatsapp.net", Receiver: "12025550199"},
			},
			"$deleted-login": {
				ID: "12025550188@s.whatsapp.net:3EB0A4", MXID: "$deleted-login", SenderMXID: owner, Timestamp: sentAt,
				Room: networkid.PortalKey{ID: "12025550101@s.whatsapp.net", Receiver: "12025550188"},
			},
		},
		logins: map[networkid.UserLoginID]*database.UserLogin{
			"12025550100": {ID: "12025550100", UserMXID: owner},
			"12025550199": {ID: "12025550199", UserMXID: other},
		},
	}

	cases := []struct {
		name  string
		user  id.UserID
		event id.EventID
		want  RespCommSyncMessage
	}{
		{"a send that WhatsApp took", owner, "$sent", RespCommSyncMessage{Delivered: true, At: sentAt.UnixMilli()}},
		{"a group portal with no receiver", owner, "$group", RespCommSyncMessage{Delivered: true, At: sentAt.UnixMilli()}},
		{"a deleted receiver login keeps the sender check", owner, "$deleted-login", RespCommSyncMessage{Delivered: true, At: sentAt.UnixMilli()}},
		{"no row", owner, "$unknown", RespCommSyncMessage{}},
		{"a row with no remote id", owner, "$no-remote-id", RespCommSyncMessage{}},
		{"another user asks", other, "$sent", RespCommSyncMessage{}},
		{"the receiver login is another user's", owner, "$foreign-portal", RespCommSyncMessage{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := commSyncMessageDelivered(ctx, store, c.user, c.event)
			noErr(t, err)
			equal(t, c.want, got, c.name)
		})
	}

	t.Run("a database error is an error, never an answer", func(t *testing.T) {
		_, err := commSyncMessageDelivered(ctx, &fakeMessageStore{err: errors.New("db down")}, owner, "$sent")
		isErr(t, err)
	})
}

func TestCommSyncMessageRouteNeedsAnEventID(t *testing.T) {
	handler := handleCommSyncMessage(nil, &fakeMessageStore{})
	for _, query := range []string{"", "?event_id=", "?event_id=not-an-event"} {
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequest(http.MethodGet, "/v3/commsync/message"+query, nil))
		equal(t, http.StatusBadRequest, rec.Code, query)
		isTrue(t, strings.Contains(rec.Body.String(), "M_INVALID_PARAM"), query)
	}
}
