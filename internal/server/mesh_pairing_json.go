package server

import (
	"encoding/json"
	"strconv"
)

func appendJSONString(b []byte, s string) []byte {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == '"' || c == '\\' || c >= 0x80 {
			encoded, err := json.Marshal(s)
			if err != nil {
				return append(b, `""`...)
			}
			return append(b, encoded...)
		}
	}
	b = append(b, '"')
	b = append(b, s...)
	b = append(b, '"')
	return b
}

func appendMeshPeerJSON(b []byte, p *MeshPeer) []byte {
	return appendMeshPeerJSONMode(b, p, true)
}

func appendMeshPeerJSONMode(b []byte, p *MeshPeer, includeTokenHash bool) []byte {
	b = append(b, `{"id":`...)
	b = appendJSONString(b, p.ID)
	b = append(b, `,"peerId":`...)
	b = appendJSONString(b, p.PeerID)
	b = append(b, `,"deviceName":`...)
	b = appendJSONString(b, p.DeviceName)
	if p.OS != "" {
		b = append(b, `,"os":`...)
		b = appendJSONString(b, p.OS)
	}
	if p.Arch != "" {
		b = append(b, `,"arch":`...)
		b = appendJSONString(b, p.Arch)
	}
	if p.App != "" {
		b = append(b, `,"app":`...)
		b = appendJSONString(b, p.App)
	}
	if p.Version != "" {
		b = append(b, `,"version":`...)
		b = appendJSONString(b, p.Version)
	}
	if p.ProtocolVersion > 0 {
		b = append(b, `,"protocolVersion":`...)
		b = strconv.AppendInt(b, int64(p.ProtocolVersion), 10)
	}
	b = append(b, `,"joinedAt":`...)
	b = appendJSONString(b, p.JoinedAt)
	b = append(b, `,"lastSeenAt":`...)
	b = appendJSONString(b, p.LastSeenAt)
	if p.Online != nil {
		b = append(b, `,"online":`...)
		b = strconv.AppendBool(b, *p.Online)
	}
	if p.IsSelf {
		b = append(b, `,"isSelf":true`...)
	}
	if p.HostURL != "" {
		b = append(b, `,"hostUrl":`...)
		b = appendJSONString(b, p.HostURL)
	}
	if p.DesktopTarget != "" {
		b = append(b, `,"desktopTarget":`...)
		b = appendJSONString(b, p.DesktopTarget)
	}
	if p.Source != "" {
		b = append(b, `,"source":`...)
		b = appendJSONString(b, p.Source)
	}
	if p.AllowPeerView {
		b = append(b, `,"allowPeerView":true`...)
	}
	if p.AllowPeerControl {
		b = append(b, `,"allowPeerControl":true`...)
	}
	if includeTokenHash && p.SessionTokenHash != "" {
		b = append(b, `,"sessionTokenHash":`...)
		b = appendJSONString(b, p.SessionTokenHash)
	}
	b = append(b, '}')
	return b
}

func appendPeersResponseJSON(b []byte, peers []MeshPeer) []byte {
	b = append(b, `{"peers":[`...)
	for i := range peers {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendMeshPeerJSONMode(b, &peers[i], false)
	}
	b = append(b, "]}\n"...)
	return b
}

func appendDegradedPeersResponseJSON(b []byte, peers []MeshPeer, pebbleDaemonUnreachable bool, syncError string) []byte {
	b = append(b, `{"peers":[`...)
	for i := range peers {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendMeshPeerJSONMode(b, &peers[i], false)
	}
	b = append(b, `],"degraded":true`...)
	if pebbleDaemonUnreachable {
		b = append(b, `,"pebbleDaemonUnreachable":true`...)
	}
	if syncError != "" {
		b = append(b, `,"syncError":`...)
		b = appendJSONString(b, syncError)
	}
	b = append(b, "}\n"...)
	return b
}

func appendMeshInviteJSON(b []byte, inv *MeshInvite) []byte {
	b = append(b, `{"id":`...)
	b = appendJSONString(b, inv.ID)
	b = append(b, `,"uri":`...)
	b = appendJSONString(b, inv.URI)
	b = append(b, `,"hostUrl":`...)
	b = appendJSONString(b, inv.HostURL)
	b = append(b, `,"peerId":`...)
	b = appendJSONString(b, inv.PeerID)
	b = append(b, `,"hostname":`...)
	b = appendJSONString(b, inv.Hostname)
	if inv.MeshID != "" {
		b = append(b, `,"meshId":`...)
		b = appendJSONString(b, inv.MeshID)
	}
	if inv.MeshSize != 0 {
		b = append(b, `,"meshSize":`...)
		b = strconv.AppendInt(b, int64(inv.MeshSize), 10)
	}
	b = append(b, `,"createdAt":`...)
	b = appendJSONString(b, inv.CreatedAt)
	b = append(b, `,"expiresAt":`...)
	b = appendJSONString(b, inv.ExpiresAt)
	b = append(b, `,"ttlSeconds":`...)
	b = strconv.AppendInt(b, int64(inv.TTLSeconds), 10)
	b = append(b, `,"maxUses":`...)
	b = strconv.AppendInt(b, int64(inv.MaxUses), 10)
	b = append(b, `,"usedCount":`...)
	b = strconv.AppendInt(b, int64(inv.UsedCount), 10)
	b = append(b, '}')
	return b
}

func appendMeshInvitesListJSON(b []byte, invites []MeshInvite, peers []MeshPeer) []byte {
	b = append(b, `{"invites":[`...)
	for i := range invites {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendMeshInviteJSON(b, &invites[i])
	}
	b = append(b, `],"peers":[`...)
	for i := range peers {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendMeshPeerJSONMode(b, &peers[i], false)
	}
	b = append(b, "]}\n"...)
	return b
}

func appendPendingJoinRequestJSON(b []byte, req *PendingJoinRequest) []byte {
	b = append(b, `{"requestId":`...)
	b = appendJSONString(b, req.ID)
	b = append(b, `,"inviteId":`...)
	b = appendJSONString(b, req.InviteID)
	b = append(b, `,"deviceName":`...)
	b = appendJSONString(b, req.DeviceName)
	if req.OS != "" {
		b = append(b, `,"os":`...)
		b = appendJSONString(b, req.OS)
	}
	if req.Arch != "" {
		b = append(b, `,"arch":`...)
		b = appendJSONString(b, req.Arch)
	}
	if req.App != "" {
		b = append(b, `,"app":`...)
		b = appendJSONString(b, req.App)
	}
	if req.Version != "" {
		b = append(b, `,"version":`...)
		b = appendJSONString(b, req.Version)
	}
	if req.ProtocolVersion > 0 {
		b = append(b, `,"protocolVersion":`...)
		b = strconv.AppendInt(b, int64(req.ProtocolVersion), 10)
	}
	if req.Compat != nil {
		if raw, err := json.Marshal(req.Compat); err == nil {
			b = append(b, `,"compat":`...)
			b = append(b, raw...)
		}
	}
	if req.PeerID != "" {
		b = append(b, `,"peerId":`...)
		b = appendJSONString(b, req.PeerID)
	}
	if req.RemoteAddr != "" {
		b = append(b, `,"remoteAddr":`...)
		b = appendJSONString(b, req.RemoteAddr)
	}
	if req.HostURL != "" {
		b = append(b, `,"hostUrl":`...)
		b = appendJSONString(b, req.HostURL)
	}
	if req.Direction != "" {
		b = append(b, `,"direction":`...)
		b = appendJSONString(b, req.Direction)
	}
	if req.TargetMeshID != "" {
		b = append(b, `,"targetMeshId":`...)
		b = appendJSONString(b, req.TargetMeshID)
	}
	if req.TargetMeshName != "" {
		b = append(b, `,"targetMeshName":`...)
		b = appendJSONString(b, req.TargetMeshName)
	}
	if req.TargetHostURL != "" {
		b = append(b, `,"targetHostUrl":`...)
		b = appendJSONString(b, req.TargetHostURL)
	}
	b = append(b, `,"sasCode":`...)
	b = appendJSONString(b, req.SASCode)
	b = append(b, `,"status":`...)
	b = appendJSONString(b, req.Status)
	b = append(b, `,"createdAt":`...)
	b = appendJSONString(b, req.CreatedAt)
	b = append(b, `,"expiresAt":`...)
	b = appendJSONString(b, req.ExpiresAt)
	b = append(b, '}')
	return b
}

func appendMeshJoinRequestsListJSON(b []byte, requests []PendingJoinRequest) []byte {
	b = append(b, `{"requests":[`...)
	for i := range requests {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendPendingJoinRequestJSON(b, &requests[i])
	}
	b = append(b, "]}\n"...)
	return b
}

func appendPersistedPeersSliceJSON(b []byte, peers []MeshPeer) []byte {
	b = append(b, `{"version":1,"peers":[`...)
	for i := range peers {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendMeshPeerJSON(b, &peers[i])
	}
	b = append(b, "]}\n"...)
	return b
}

func appendPeersUpdatedInviteEventJSON(dst []byte, reason, inviteID string) []byte {
	dst = append(dst, `{"inviteId":`...)
	dst = appendJSONString(dst, inviteID)
	dst = append(dst, `,"reason":`...)
	dst = appendJSONString(dst, reason)
	return append(dst, '}')
}

func appendMeshInviteCreatedJSON(dst []byte, inv *MeshInvite) []byte {
	dst = append(dst, `{"invite":`...)
	dst = appendMeshInviteJSON(dst, inv)
	return append(dst, "}\n"...)
}

func appendMeshBootstrapJSON(dst []byte, bs *MeshBootstrap) []byte {
	if bs == nil {
		return append(dst, "null"...)
	}
	dst = append(dst, `{"meshId":`...)
	dst = appendJSONString(dst, bs.MeshID)
	dst = append(dst, `,"inviterPeerId":`...)
	dst = appendJSONString(dst, bs.InviterPeerID)
	dst = append(dst, `,"inviterName":`...)
	dst = appendJSONString(dst, bs.InviterName)
	dst = append(dst, `,"hostUrl":`...)
	dst = appendJSONString(dst, bs.HostURL)
	dst = append(dst, `,"sessionToken":`...)
	dst = appendJSONString(dst, bs.SessionToken)
	dst = append(dst, `,"role":`...)
	dst = appendJSONString(dst, bs.Role)
	if bs.Direction != "" {
		dst = append(dst, `,"direction":`...)
		dst = appendJSONString(dst, bs.Direction)
	}
	if bs.ServerApp != "" {
		dst = append(dst, `,"serverApp":`...)
		dst = appendJSONString(dst, bs.ServerApp)
	}
	if bs.ServerVersion != "" {
		dst = append(dst, `,"serverVersion":`...)
		dst = appendJSONString(dst, bs.ServerVersion)
	}
	if bs.ProtocolVersion > 0 {
		dst = append(dst, `,"protocolVersion":`...)
		dst = strconv.AppendInt(dst, int64(bs.ProtocolVersion), 10)
	}
	if bs.MinClientProtocol > 0 {
		dst = append(dst, `,"minClientProtocol":`...)
		dst = strconv.AppendInt(dst, int64(bs.MinClientProtocol), 10)
	}
	if bs.Compat != nil {
		if raw, err := json.Marshal(bs.Compat); err == nil {
			dst = append(dst, `,"compat":`...)
			dst = append(dst, raw...)
		}
	}
	dst = append(dst, `,"peers":`...)
	if bs.Peers == nil {
		dst = append(dst, "null"...)
	} else {
		dst = append(dst, '[')
		for i := range bs.Peers {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendMeshPeerJSONMode(dst, &bs.Peers[i], false)
		}
		dst = append(dst, ']')
	}
	return append(dst, '}')
}

func appendMeshJoinApprovedJSON(dst []byte, requestID string, bs *MeshBootstrap) []byte {
	dst = append(dst, `{"status":"approved"`...)
	if requestID != "" {
		dst = append(dst, `,"requestId":`...)
		dst = appendJSONString(dst, requestID)
	}
	dst = append(dst, `,"bootstrap":`...)
	dst = appendMeshBootstrapJSON(dst, bs)
	return append(dst, "}\n"...)
}

func appendMeshJoinPendingJSON(dst []byte, requestID, sasCode, pollNonce, inviterName, expiresAt string) []byte {
	dst = append(dst, `{"status":"pending","requestId":`...)
	dst = appendJSONString(dst, requestID)
	dst = append(dst, `,"sasCode":`...)
	dst = appendJSONString(dst, sasCode)
	dst = append(dst, `,"pollNonce":`...)
	dst = appendJSONString(dst, pollNonce)
	if inviterName != "" {
		dst = append(dst, `,"inviterName":`...)
		dst = appendJSONString(dst, inviterName)
	}
	dst = append(dst, `,"expiresAt":`...)
	dst = appendJSONString(dst, expiresAt)
	return append(dst, "}\n"...)
}

func appendJoinPollResponseJSON(dst []byte, status, requestID, sasCode, expiresAt string) []byte {
	dst = append(dst, `{"status":`...)
	dst = appendJSONString(dst, status)
	dst = append(dst, `,"requestId":`...)
	dst = appendJSONString(dst, requestID)
	if status == "pending" {
		dst = append(dst, `,"sasCode":`...)
		dst = appendJSONString(dst, sasCode)
		dst = append(dst, `,"expiresAt":`...)
		dst = appendJSONString(dst, expiresAt)
	}
	dst = append(dst, "}\n"...)
	return dst
}
