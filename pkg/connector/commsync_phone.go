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

// CommSync: the phone number of a hidden id.
//
// WhatsApp keys most direct chats by a hidden id (a LID), so the peer
// ghost of a direct room is `lid-<digits>`. CommSync files a WhatsApp
// person under their phone number when it knows it, so the WhatsApp
// thread and the text thread of one number show together on a contact.
//
// GET /_matrix/provision/v3/commsync/phone?id=lid-<digits> answers the
// phone number that the bridge's LID map holds for that hidden id. It
// answers only for a hidden id that has a direct chat with one of the
// asking user's logins, so a user cannot read the number of a person they
// do not talk to. The route reads the bridge database only.

import (
	"context"
	"net/http"
	"strings"

	"github.com/rs/zerolog"
	"go.mau.fi/util/exhttp"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/matrix"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"go.mau.fi/mautrix-whatsapp/pkg/waid"
)

// CommSyncPhonePath is the provisioning route of the phone lookup.
const CommSyncPhonePath = "GET /v3/commsync/phone"

// commSyncPhoneStore is the part of the bridge that the phone lookup reads.
type commSyncPhoneStore interface {
	HasDirectChat(ctx context.Context, portalID networkid.PortalID, logins []networkid.UserLoginID) (bool, error)
	PhoneOfLID(ctx context.Context, lid types.JID) (types.JID, error)
}

type bridgePhoneStore struct {
	portals *database.PortalQuery
	lids    store.LIDStore
}

func (s bridgePhoneStore) HasDirectChat(ctx context.Context, portalID networkid.PortalID, logins []networkid.UserLoginID) (bool, error) {
	for _, login := range logins {
		portal, err := s.portals.GetByKey(ctx, networkid.PortalKey{ID: portalID, Receiver: login})
		if err != nil {
			return false, err
		}
		if portal != nil && portal.RoomType == database.RoomTypeDM {
			return true, nil
		}
	}
	return false, nil
}

func (s bridgePhoneStore) PhoneOfLID(ctx context.Context, lid types.JID) (types.JID, error) {
	return s.lids.GetPNForLID(ctx, lid)
}

// RespCommSyncPhone is the answer of the phone lookup. Phone is empty
// when the bridge does not know the number.
type RespCommSyncPhone struct {
	Phone string `json:"phone,omitempty"`
}

// commSyncPhoneOf answers the phone lookup for one hidden id. It returns
// ok=false for an id that is not a hidden id.
func commSyncPhoneOf(ctx context.Context, s commSyncPhoneStore, logins []networkid.UserLoginID, id string) (resp RespCommSyncPhone, ok bool, err error) {
	if !strings.HasPrefix(id, waid.LIDPrefix) {
		return RespCommSyncPhone{}, false, nil
	}
	lid := waid.ParseUserID(networkid.UserID(id))
	if lid.Server != types.HiddenUserServer || lid.User == "" {
		return RespCommSyncPhone{}, false, nil
	}
	has, err := s.HasDirectChat(ctx, waid.MakePortalID(lid), logins)
	if err != nil || !has {
		return RespCommSyncPhone{}, true, err
	}
	pn, err := s.PhoneOfLID(ctx, lid)
	if err != nil || pn.IsEmpty() || pn.Server != types.DefaultUserServer {
		return RespCommSyncPhone{}, true, err
	}
	return RespCommSyncPhone{Phone: "+" + pn.User}, true, nil
}

// handleCommSyncPhone serves the phone lookup. The provisioning auth runs
// first, so the user is the owner of the token.
func handleCommSyncPhone(prov *matrix.ProvisioningAPI, s commSyncPhoneStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		var logins []networkid.UserLoginID
		if prov != nil {
			logins = prov.GetUser(r).GetUserLoginIDs()
		}
		resp, ok, err := commSyncPhoneOf(r.Context(), s, logins, id)
		if !ok {
			mautrix.MInvalidParam.WithMessage("id must be a hidden WhatsApp user ID").Write(w)
			return
		} else if err != nil {
			zerolog.Ctx(r.Context()).Err(err).Msg("Failed to read the phone number of a hidden ID")
			mautrix.MUnknown.WithMessage("Failed to read the phone number").Write(w)
			return
		}
		exhttp.WriteJSONResponse(w, http.StatusOK, resp)
	}
}
