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
	"testing"

	"go.mau.fi/whatsmeow/types"
)

func TestCanonicalOwnJID(t *testing.T) {
	own := types.NewADJID("12025550100", 0, 3)
	lid := types.NewJID("123456789012345", types.HiddenUserServer)
	peer := types.NewJID("12025550101", types.DefaultUserServer)

	equal(t, own.ToNonAD(), canonicalOwnJID(lid, own, true), "own hidden id")
	equal(t, own.ToNonAD(), canonicalOwnJID(own, own, true), "own device id")
	equal(t, peer, canonicalOwnJID(peer, own, false), "a peer")
	equal(t, lid, canonicalOwnJID(lid, types.EmptyJID, true), "no phone-number JID")
}
