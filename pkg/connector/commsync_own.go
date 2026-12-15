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

// CommSync: the login's own messages use its phone-number ghost.
//
// WhatsApp now keys many chats by a hidden id (a LID), and upstream then
// writes the login's own messages as its LID ghost. CommSync trusts a
// direct room only when its members are the user, the bot, the peer, and
// the login's own ghost, which it derives from the login id: the phone
// number. A second own ghost would fail that rule, and the room would stop
// syncing. So every own message, and the own member of every direct chat,
// uses the phone-number ghost.

import "go.mau.fi/whatsmeow/types"

// canonicalOwnJID returns the login's phone-number JID for one of its own
// JIDs, and the JID unchanged for anyone else, or when the login has no
// phone-number JID.
func canonicalOwnJID(jid, own types.JID, isOwn bool) types.JID {
	if !isOwn || own.IsEmpty() {
		return jid
	}
	return own.ToNonAD()
}
