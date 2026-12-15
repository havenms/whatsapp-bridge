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

	"go.mau.fi/whatsmeow/types"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

type fakePhoneStore struct {
	chats map[networkid.PortalID]networkid.UserLoginID
	pns   map[string]types.JID
	err   error
}

func (f fakePhoneStore) HasDirectChat(_ context.Context, portalID networkid.PortalID, logins []networkid.UserLoginID) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	owner, ok := f.chats[portalID]
	if !ok {
		return false, nil
	}
	for _, l := range logins {
		if l == owner {
			return true, nil
		}
	}
	return false, nil
}

func (f fakePhoneStore) PhoneOfLID(_ context.Context, lid types.JID) (types.JID, error) {
	return f.pns[lid.User], nil
}

func TestCommSyncPhoneOf(t *testing.T) {
	ctx := context.Background()
	s := fakePhoneStore{
		chats: map[networkid.PortalID]networkid.UserLoginID{
			"123456789012345@lid": "12025550100",
			"123456789012346@lid": "12025550100",
		},
		pns: map[string]types.JID{
			"123456789012345": types.NewJID("12025550101", types.DefaultUserServer),
		},
	}
	mine := []networkid.UserLoginID{"12025550100"}

	resp, ok, err := commSyncPhoneOf(ctx, s, mine, "lid-123456789012345")
	noErr(t, err)
	isTrue(t, ok, "a hidden id")
	equal(t, "+12025550101", resp.Phone, "a known number")

	resp, _, err = commSyncPhoneOf(ctx, s, mine, "lid-123456789012346")
	noErr(t, err)
	equal(t, "", resp.Phone, "an unknown number")

	resp, _, err = commSyncPhoneOf(ctx, s, []networkid.UserLoginID{"12025550199"}, "lid-123456789012345")
	noErr(t, err)
	equal(t, "", resp.Phone, "a chat of another login")

	for _, id := range []string{"", "12025550101", "bot-123", "lid-"} {
		_, ok, _ = commSyncPhoneOf(ctx, s, mine, id)
		isFalse(t, ok, id)
	}

	_, _, err = commSyncPhoneOf(ctx, fakePhoneStore{err: errors.New("db down")}, mine, "lid-123456789012345")
	isErr(t, err)
}

func TestCommSyncPhoneRouteNeedsAHiddenID(t *testing.T) {
	handler := handleCommSyncPhone(nil, fakePhoneStore{})
	for _, query := range []string{"", "?id=", "?id=12025550101"} {
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequest(http.MethodGet, "/v3/commsync/phone"+query, nil))
		equal(t, http.StatusBadRequest, rec.Code, query)
		isTrue(t, strings.Contains(rec.Body.String(), "M_INVALID_PARAM"), query)
	}
}
