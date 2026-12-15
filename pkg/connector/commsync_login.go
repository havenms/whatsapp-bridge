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

// CommSync: one WhatsApp account signs in on one Matrix user only.
//
// Upstream, a login that already exists on another Matrix user is moved to
// the new user (DeleteOnConflict). In CommSync every Matrix user is one
// CommSync line, so a move would hand one person's WhatsApp to another line
// without a word. The bridge now refuses the second sign-in with
// FI.MAU.WHATSAPP.LOGIN_IN_USE, and it unlinks the device that the refused
// sign-in just added to the phone, so no linked device stays behind.

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types/events"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"
)

// ErrLoginInUse refuses a sign-in of a WhatsApp account that another
// Matrix user holds.
var ErrLoginInUse = bridgev2.RespError{
	ErrCode:    "FI.MAU.WHATSAPP.LOGIN_IN_USE",
	Err:        "This WhatsApp account is already signed in on another user.",
	StatusCode: http.StatusConflict,
}

// commSyncUnlinkTimeout bounds the unlink of a refused device.
const commSyncUnlinkTimeout = 20 * time.Second

// commSyncLoginLookup finds an existing login by id.
type commSyncLoginLookup interface {
	GetExistingUserLoginByID(ctx context.Context, loginID networkid.UserLoginID) (*bridgev2.UserLogin, error)
}

// commSyncLoginInUse is true when another Matrix user holds the login.
func commSyncLoginInUse(ctx context.Context, lookup commSyncLoginLookup, loginID networkid.UserLoginID, user id.UserID) (bool, error) {
	existing, err := lookup.GetExistingUserLoginByID(ctx, loginID)
	if err != nil {
		return false, err
	}
	return existing != nil && existing.UserMXID != user, nil
}

// unlinkRefusedDevice removes the device of a refused sign-in from the
// phone. It reconnects the pairing client once, asks WhatsApp to remove the
// device, and disconnects. It never reconnects again. A failure is logged
// only: the person can still remove the device in WhatsApp.
func unlinkRefusedDevice(ctx context.Context, cli *whatsmeow.Client) {
	if cli == nil || cli.Store == nil || cli.Store.ID == nil {
		return
	}
	log := zerolog.Ctx(ctx)
	connected := make(chan struct{}, 1)
	handler := cli.AddEventHandler(func(evt any) {
		if _, ok := evt.(*events.Connected); ok {
			select {
			case connected <- struct{}{}:
			default:
			}
		}
	})
	defer cli.RemoveEventHandler(handler)
	cli.EnableAutoReconnect = false
	defer cli.Disconnect()

	ctx, cancel := context.WithTimeout(ctx, commSyncUnlinkTimeout)
	defer cancel()
	if !cli.IsConnected() {
		if err := cli.Connect(); err != nil {
			log.Warn().Err(err).Msg("Failed to connect to unlink a refused WhatsApp device")
			return
		}
		select {
		case <-connected:
		case <-ctx.Done():
			log.Warn().Msg("Timed out waiting to unlink a refused WhatsApp device")
			return
		}
	}
	if err := cli.Logout(ctx); err != nil && !errors.Is(err, whatsmeow.ErrNotLoggedIn) {
		log.Warn().Err(err).Msg("Failed to unlink a refused WhatsApp device")
	}
}
