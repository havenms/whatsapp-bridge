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

// CommSync: the changes that CommSync needs in this bridge.
//
//  1. The route POST /_matrix/provision/v3/commsync/direct/{identifier}
//     opens the direct room of one WhatsApp user. It is the upstream
//     create_dm handler on a CommSync path, so CommSync can tell a bridge
//     with this patch from one without it.
//  2. The route GET /_matrix/provision/v3/commsync/message tells CommSync
//     if WhatsApp took a send. It reads the bridge message table only, and
//     never sends anything to WhatsApp.
//  3. matrix.message_status_events is always true, because CommSync reads
//     the status of every send.
//  4. Every bridge.cleanup_on_logout.bad_credentials action is always
//     nothing, because the send check reads the message table after a
//     session loss. A manual logout keeps the cleanup of the config.
//  5. One WhatsApp account signs in on one Matrix user only
//     (commsync_login.go), and the login's own messages use its
//     phone-number ghost (commsync_own.go).
//  6. The route GET /_matrix/provision/v3/commsync/phone answers the phone
//     number of a hidden id (commsync_phone.go).

import (
	"context"
	"net/http"

	"github.com/rs/zerolog"
	"go.mau.fi/util/exhttp"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/bridgeconfig"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/matrix"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"
)

// CommSyncDirectPath is the provisioning route that opens a direct room.
const CommSyncDirectPath = "POST /v3/commsync/direct/{identifier}"

// CommSyncMessagePath is the provisioning route of the send check.
const CommSyncMessagePath = "GET /v3/commsync/message"

// commSyncInit sets the two settings that CommSync needs. Init runs before
// any connector starts, so no send goes out with a setting off.
func (wa *WhatsAppConnector) commSyncInit(bridge *bridgev2.Bridge) {
	if mx, ok := bridge.Matrix.(*matrix.Connector); ok && forceMessageStatusEvents(mx.Config) {
		bridge.Log.Warn().Msg("matrix.message_status_events was false; the bridge sets it to true, because CommSync reads the status of every send")
	}
	// The send check reads the message table after a session loss, so that
	// logout must keep the portals and their messages.
	if forceKeepOnBadCredentials(bridge.Config) {
		bridge.Log.Warn().Msg("bridge.cleanup_on_logout.bad_credentials had an action; the bridge sets it to nothing, because CommSync reads the message table after a session loss")
	}
}

// commSyncRoutes adds the two CommSync provisioning routes.
func (wa *WhatsAppConnector) commSyncRoutes() {
	mx, ok := wa.Bridge.Matrix.(*matrix.Connector)
	if !ok || mx.Provisioning == nil || mx.Provisioning.Router == nil {
		return
	}
	mx.Provisioning.Router.HandleFunc(CommSyncDirectPath, mx.Provisioning.PostCreateDM)
	mx.Provisioning.Router.HandleFunc(CommSyncMessagePath, handleCommSyncMessage(mx.Provisioning, bridgeMessageStore{db: wa.Bridge.DB}))
	mx.Provisioning.Router.HandleFunc(CommSyncPhonePath, handleCommSyncPhone(mx.Provisioning, bridgePhoneStore{portals: wa.Bridge.DB.Portal, lids: wa.DeviceStore.LIDMap}))
}

// forceMessageStatusEvents sets matrix.message_status_events to true. It
// returns true when the config had it off. A nil config changes nothing.
func forceMessageStatusEvents(cfg *bridgeconfig.Config) bool {
	if cfg == nil || cfg.Matrix.MessageStatusEvents {
		return false
	}
	cfg.Matrix.MessageStatusEvents = true
	return true
}

// forceKeepOnBadCredentials sets every bridge.cleanup_on_logout.bad_credentials
// action to nothing. It returns true when the config had another action. A
// nil config changes nothing.
//
// CommSync asks the send check about the open sends of a login right after a
// session loss (bad credentials). A cleanup there would delete the portals and
// their message rows, so the check would always answer false, and a send that
// WhatsApp took would show Not delivered. A manual logout is different: it is
// the removal of the line in CommSync, so its cleanup (bridgev2.yq) deletes
// the login's own portals, and CommSync then purges the rooms from the
// homeserver (apps/server/src/providers/bridge/purge.ts).
func forceKeepOnBadCredentials(cfg *bridgeconfig.BridgeConfig) bool {
	if cfg == nil {
		return false
	}
	bc := &cfg.CleanupOnLogout.BadCredentials
	changed := false
	for _, action := range []*bridgeconfig.CleanupAction{&bc.Private, &bc.Relayed, &bc.SharedNoUsers, &bc.SharedHasUsers} {
		if *action != bridgeconfig.CleanupActionNothing && *action != bridgeconfig.CleanupActionNull {
			*action = bridgeconfig.CleanupActionNothing
			changed = true
		}
	}
	return changed
}

// commSyncMessageStore is the part of the bridge database that the send
// check reads.
type commSyncMessageStore interface {
	GetPartByMXID(ctx context.Context, mxid id.EventID) (*database.Message, error)
	GetLoginByID(ctx context.Context, loginID networkid.UserLoginID) (*database.UserLogin, error)
}

type bridgeMessageStore struct {
	db *database.Database
}

func (s bridgeMessageStore) GetPartByMXID(ctx context.Context, mxid id.EventID) (*database.Message, error) {
	return s.db.Message.GetPartByMXID(ctx, mxid)
}

func (s bridgeMessageStore) GetLoginByID(ctx context.Context, loginID networkid.UserLoginID) (*database.UserLogin, error) {
	return s.db.UserLogin.GetByID(ctx, loginID)
}

// RespCommSyncMessage is the answer of the send check. At is the time that
// WhatsApp gave the message, in milliseconds since the epoch.
type RespCommSyncMessage struct {
	Delivered bool  `json:"delivered"`
	At        int64 `json:"at,omitempty"`
}

// commSyncMessageDelivered answers the send check for one Matrix event.
//
// The answer is delivered only when all of these are true:
//   - the message table has a row for the event, with a remote message id;
//   - the asking user sent the event;
//   - when the row names a receiver login that still exists, the asking
//     user holds that login.
//
// Any other row, or no row, is not delivered.
func commSyncMessageDelivered(ctx context.Context, store commSyncMessageStore, user id.UserID, eventID id.EventID) (RespCommSyncMessage, error) {
	msg, err := store.GetPartByMXID(ctx, eventID)
	if err != nil {
		return RespCommSyncMessage{}, err
	}
	if msg == nil || msg.ID == "" || msg.SenderMXID != user {
		return RespCommSyncMessage{}, nil
	}
	if msg.Room.Receiver != "" {
		login, err := store.GetLoginByID(ctx, msg.Room.Receiver)
		if err != nil {
			return RespCommSyncMessage{}, err
		}
		if login != nil && login.UserMXID != user {
			return RespCommSyncMessage{}, nil
		}
	}
	resp := RespCommSyncMessage{Delivered: true}
	if !msg.Timestamp.IsZero() {
		resp.At = msg.Timestamp.UnixMilli()
	}
	return resp, nil
}

// handleCommSyncMessage serves the send check. The provisioning auth runs
// first, so the user is the owner of the token.
func handleCommSyncMessage(prov *matrix.ProvisioningAPI, store commSyncMessageStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		eventID := id.EventID(r.URL.Query().Get("event_id"))
		if eventID == "" || eventID[0] != '$' {
			mautrix.MInvalidParam.WithMessage("event_id must be a Matrix event ID").Write(w)
			return
		}
		resp, err := commSyncMessageDelivered(r.Context(), store, prov.GetUser(r).MXID, eventID)
		if err != nil {
			zerolog.Ctx(r.Context()).Err(err).Msg("Failed to read the message table for a send check")
			mautrix.MUnknown.WithMessage("Failed to read the message").Write(w)
			return
		}
		exhttp.WriteJSONResponse(w, http.StatusOK, resp)
	}
}
