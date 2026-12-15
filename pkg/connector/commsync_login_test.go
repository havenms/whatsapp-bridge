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
	"testing"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"
)

type fakeLoginLookup struct {
	logins map[networkid.UserLoginID]*bridgev2.UserLogin
	err    error
}

func (f fakeLoginLookup) GetExistingUserLoginByID(_ context.Context, loginID networkid.UserLoginID) (*bridgev2.UserLogin, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.logins[loginID], nil
}

func TestCommSyncLoginInUse(t *testing.T) {
	ctx := context.Background()
	const owner = id.UserID("@cs-owner:example.com")
	const other = id.UserID("@cs-other:example.com")
	lookup := fakeLoginLookup{logins: map[networkid.UserLoginID]*bridgev2.UserLogin{
		"12025550100": {UserLogin: &database.UserLogin{ID: "12025550100", UserMXID: owner}},
	}}

	inUse, err := commSyncLoginInUse(ctx, lookup, "12025550100", owner)
	noErr(t, err)
	isFalse(t, inUse, "the same user signs in again")

	inUse, err = commSyncLoginInUse(ctx, lookup, "12025550100", other)
	noErr(t, err)
	isTrue(t, inUse, "another user holds the account")

	inUse, err = commSyncLoginInUse(ctx, lookup, "12025550101", other)
	noErr(t, err)
	isFalse(t, inUse, "a new account")

	_, err = commSyncLoginInUse(ctx, fakeLoginLookup{err: errors.New("db down")}, "12025550100", owner)
	isErr(t, err)
}

func TestErrLoginInUse(t *testing.T) {
	equal(t, "FI.MAU.WHATSAPP.LOGIN_IN_USE", ErrLoginInUse.ErrCode, "errcode")
	equal(t, http.StatusConflict, ErrLoginInUse.StatusCode, "status")
}

func TestUnlinkRefusedDeviceWithoutDevice(t *testing.T) {
	// No client and no device: nothing to unlink, and no panic.
	unlinkRefusedDevice(context.Background(), nil)
}
