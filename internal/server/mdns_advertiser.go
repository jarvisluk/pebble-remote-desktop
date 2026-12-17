package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
)

const (
	mdnsMulticastIP4 = "224.0.0.251"
	mdnsPort         = 5353
	mdnsDefaultTTL   = 120

	dnsTypeA    uint16 = 1
	dnsTypePTR  uint16 = 12
	dnsTypeTXT  uint16 = 16
	dnsTypeAAAA uint16 = 28
	dnsTypeSRV  uint16 = 33
	dnsTypeANY  uint16 = 255
	dnsClassIN  uint16 = 1
)

var (
	// Canonical single service type for pebble-remote-desktop (no legacy double-advertising).
	canonicalMDNSServiceType = mesh.MDNSRemoteDesktopServiceType
	legacyMDNSServiceType    = mesh.MDNSDesktopLegacyServiceType
)

func isLoopbackListenAddr(addr string) bool {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return true
	}
	host := trimmed
	if h, _, err := net.SplitHostPort(trimmed); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if host == "" || host == "0.0.0.0" || host == "::" || host == "*" {
		return false
	}
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

// cleanLANHostname normalizes a computer hostname for LAN advertisement and discovery:
// - strips leading "host:"
// - strips trailing ".local." / ".local" / "."
// - strips trailing Bonjour conflict suffixes like " (2)", " (3)"
func cleanLANHostname(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) >= 5 && strings.EqualFold(s[:5], "host:") {
		s = strings.TrimSpace(s[5:])
	}
	for {
		prev := s
		for strings.HasSuffix(s, ".") {
			s = strings.TrimSpace(s[:len(s)-1])
		}
		if len(s) >= 6 && strings.EqualFold(s[len(s)-6:], ".local") {
			s = strings.TrimSpace(s[:len(s)-6])
		}
		s = stripBonjourConflictSuffix(s)
		if s == prev {
			break
		}
	}
	return s
}

// stripBonjourConflictSuffix removes a trailing Bonjour conflict suffix like " (2)" or " (12)"
// when preceded by a non-empty hostname prefix.
func stripBonjourConflictSuffix(s string) string {
	for {
		n := len(s)
		if n < 4 || s[n-1] != ')' {
			return s
		}
		openIdx := strings.LastIndexByte(s, '(')
		if openIdx <= 0 || openIdx+1 >= n-1 {
			return s
		}
		allDigits := true
		for i := openIdx + 1; i < n-1; i++ {
			if s[i] < '0' || s[i] > '9' {
				allDigits = false
				break
			}
		}
		if !allDigits {
			return s
		}
		prefix := strings.TrimSpace(s[:openIdx])
		if prefix == "" || len(prefix) == openIdx {
			// Require whitespace before '(' so names like "host(2)" aren't altered unexpectedly,
			// unless standard Bonjour "Name (2)" spacing is present.
			return s
		}
		s = prefix
	}
}

type cachedLANBase struct {
	rawHostname   string
	rawNodeID     string
	rawListenAddr string
	rawVersion    string
	displayName   string
	peerID        string
	meshID        string
	port          int
}

var lanServiceBaseCache atomic.Pointer[cachedLANBase]

// buildLANServiceInfo constructs the mDNS/Bonjour service metadata advertised on LAN.
// Uses a lock-free cache for static server identity fields (hostname, peerID, meshID, port)
// to avoid repeated blake2b hashing and string allocations on every refresh/query.
func (s *Server) buildLANServiceInfo() (mesh.LANServiceInfo, bool) {
	if s == nil {
		return mesh.LANServiceInfo{}, false
	}

	var displayName, peerID, meshID string
	var port int

	if c := lanServiceBaseCache.Load(); c != nil &&
		c.rawHostname == s.hostname &&
		c.rawNodeID == s.nodeID &&
		c.rawListenAddr == s.listenAddr &&
		c.rawVersion == s.version &&
		c.port > 0 {
		displayName = c.displayName
		peerID = c.peerID
		meshID = c.meshID
		port = c.port
	} else {
		portStr := s.resolveHostPort(nil)
		p, err := strconv.Atoi(strings.TrimSpace(portStr))
		if err != nil || p <= 0 || p > 65535 {
			return mesh.LANServiceInfo{}, false
		}
		port = p
		displayName = cleanLANHostname(s.hostname)
		if displayName == "" {
			displayName = "Pebble"
		}
		peerID = strings.TrimSpace(s.nodeID)
		if peerID == "" {
			peerID = displayName
		}
		meshID = mesh.MeshIDFromSeed(peerID)
		if meshID == "" {
			meshID = mesh.MeshIDFromSeed(displayName)
		}
		lanServiceBaseCache.Store(&cachedLANBase{
			rawHostname:   s.hostname,
			rawNodeID:     s.nodeID,
			rawListenAddr: s.listenAddr,
			rawVersion:    s.version,
			displayName:   displayName,
			peerID:        peerID,
			meshID:        meshID,
			port:          port,
		})
	}

	meshPeers := 0
	if s.pebbleClient != nil {
		meshPeers = s.pebbleClient.CachedMeshPeerCount()
	}

	// Advertise ONLY the canonical _pebble-remote._tcp.local. service with explicit
	// service=pebble-remote-desktop isolation (no legacy _pebble-desktop._tcp double-advertising).
	return mesh.LANServiceInfo{
		PeerID:      peerID,
		MeshID:      meshID,
		HostID:      displayName,
		Name:        displayName,
		Hostname:    displayName,
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		Service:     AppName,
		ServiceType: canonicalMDNSServiceType,
		HTTPPort:    port,
		MeshPeers:   meshPeers,
		Version:     s.version,
	}, true
}

// sanitizeInstanceLabel produces a clean Bonjour/mDNS instance label without ".local" or "(2)".
func sanitizeInstanceLabel(info mesh.LANServiceInfo) string {
	raw := cleanLANHostname(info.Name)
	if raw == "" {
		raw = cleanLANHostname(info.Hostname)
	}
	var b [60]byte
	n := 0
	for i := 0; i < len(raw) && n < len(b); i++ {
		c := raw[i]
		if c < 0x20 || c == 0x7f || c == '.' {
			continue
		}
		b[n] = c
		n++
	}
	out := strings.TrimSpace(string(b[:n]))
	if out == "" {
		return "Pebble"
	}
	return out
}

func sanitizeHostLabel(shortID string) string {
	var b [48]byte
	n := 0
	s := strings.TrimSpace(shortID)
	for i := 0; i < len(s) && n < len(b); i++ {
		c := s[i]
		switch {
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_':
			b[n] = c
			n++
		case c == ' ':
			b[n] = '-'
			n++
		}
	}
	out := strings.Trim(string(b[:n]), "-_")
	if out == "" {
		return "pebble"
	}
	return out
}

func normalizeServiceTypeFast(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return canonicalMDNSServiceType
	}
	if s == canonicalMDNSServiceType || s == legacyMDNSServiceType || s == mesh.MDNSServiceType {
		return s
	}
	s = strings.TrimSuffix(s, ".")
	if len(s) < 6 || !strings.EqualFold(s[len(s)-6:], ".local") {
		s += ".local"
	}
	return s + "."
}

func mdnsRegTypeFast(serviceType string) string {
	s := strings.TrimSuffix(normalizeServiceTypeFast(serviceType), ".")
	if len(s) >= 6 && strings.EqualFold(s[len(s)-6:], ".local") {
		s = s[:len(s)-6]
	}
	return s
}

func appendDNSName(dst []byte, name string) ([]byte, error) {
	s := strings.TrimSpace(name)
	for strings.HasSuffix(s, ".") {
		s = s[:len(s)-1]
	}
	if s == "" {
		return append(dst, 0), nil
	}
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == '.' {
			l := i - start
			if l == 0 || l > 63 {
				return dst, errors.New("invalid dns label")
			}
			dst = append(dst, byte(l))
			dst = append(dst, s[start:i]...)
			start = i + 1
		}
	}
	return append(dst, 0), nil
}

func appendTXTKV(dst []byte, key, val string) []byte {
	val = strings.TrimSpace(val)
	if val == "" {
		return dst
	}
	total := len(key) + 1 + len(val)
	if total > 255 {
		val = val[:255-len(key)-1]
		total = 255
	}
	dst = append(dst, byte(total))
	dst = append(dst, key...)
	dst = append(dst, '=')
	dst = append(dst, val...)
	return dst
}

func appendTXTInt(dst []byte, key string, val int) []byte {
	if val <= 0 {
		return dst
	}
	var numBuf [16]byte
	num := strconv.AppendInt(numBuf[:0], int64(val), 10)
	total := len(key) + 1 + len(num)
	dst = append(dst, byte(total))
	dst = append(dst, key...)
	dst = append(dst, '=')
	dst = append(dst, num...)
	return dst
}

// buildMDNSResponsePacketFast builds a wire-compatible RFC 6762 mDNS response packet
// in a single pre-sized buffer without intermediate maps, sorts, or bytes.Buffer allocations.
func buildMDNSResponsePacketFast(info mesh.LANServiceInfo, ttl uint32) ([]byte, error) {
	peerID := strings.TrimSpace(info.PeerID)
	if peerID == "" {
		return nil, errors.New("peer id is required for mdns announcement")
	}
	svcType := normalizeServiceTypeFast(info.ServiceType)
	port := info.HTTPPort
	if port <= 0 || port > 65535 {
		port = info.MeshPort
	}
	if port <= 0 || port > 65535 {
		return nil, errors.New("valid port is required for mdns announcement")
	}

	ips := info.IPs
	if len(ips) == 0 {
		ips = mesh.CollectLANIPv4s()
	}
	var ipv4s [8][4]byte
	ipCount := 0
	for _, ip := range ips {
		if ip4 := ip.To4(); ip4 != nil && ipCount < len(ipv4s) {
			copy(ipv4s[ipCount][:], ip4)
			ipCount++
		}
	}

	shortID := peerID
	if len(shortID) > 10 {
		shortID = shortID[:10]
	}
	instanceLabel := sanitizeInstanceLabel(info)
	if instanceLabel == "Pebble" {
		instanceLabel = "Pebble-" + sanitizeHostLabel(shortID)
	}
	if len(instanceLabel) > 63 {
		instanceLabel = instanceLabel[:63]
	}
	displayName := cleanLANHostname(info.Name)
	if displayName == "" {
		displayName = cleanLANHostname(info.Hostname)
	}
	if displayName == "" {
		displayName = "Pebble"
	}
	hostname := cleanLANHostname(info.Hostname)
	if hostname == "" {
		hostname = displayName
	}
	osName := strings.TrimSpace(info.OS)
	if osName == "" {
		osName = runtime.GOOS
	}
	archName := strings.TrimSpace(info.Arch)
	if archName == "" {
		archName = runtime.GOARCH
	}
	svcKind := strings.TrimSpace(info.Service)
	if svcKind == "" {
		svcKind = AppName
	}

	// Single pre-sized buffer for the full DNS response packet.
	buf := make([]byte, 12, 512)
	binary.BigEndian.PutUint16(buf[2:4], 0x8400)
	binary.BigEndian.PutUint16(buf[6:8], uint16(3+ipCount))

	// Helper to append RR header and return rdlen offset.
	appendRRHeader := func(rrType, rrClass uint16) int {
		pos := len(buf)
		buf = append(buf, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
		binary.BigEndian.PutUint16(buf[pos:pos+2], rrType)
		binary.BigEndian.PutUint16(buf[pos+2:pos+4], rrClass)
		binary.BigEndian.PutUint32(buf[pos+4:pos+8], ttl)
		return pos + 8
	}

	// 1. PTR RR: <svcType> -> <instanceLabel>.<svcType>
	var err error
	if buf, err = appendDNSName(buf, svcType); err != nil {
		return nil, err
	}
	rdLenPos := appendRRHeader(dnsTypePTR, dnsClassIN)
	rdataStart := len(buf)
	buf = append(buf, byte(len(instanceLabel)))
	buf = append(buf, instanceLabel...)
	if buf, err = appendDNSName(buf, svcType); err != nil {
		return nil, err
	}
	binary.BigEndian.PutUint16(buf[rdLenPos:rdLenPos+2], uint16(len(buf)-rdataStart))

	// 2. SRV RR: <instanceLabel>.<svcType> -> priority=0 weight=0 port=<port> target=pebble-<shortID>.local.
	buf = append(buf, byte(len(instanceLabel)))
	buf = append(buf, instanceLabel...)
	if buf, err = appendDNSName(buf, svcType); err != nil {
		return nil, err
	}
	rdLenPos = appendRRHeader(dnsTypeSRV, dnsClassIN|0x8000)
	rdataStart = len(buf)
	buf = append(buf, 0, 0, 0, 0, byte(port>>8), byte(port))
	hostLabel := "pebble-" + sanitizeHostLabel(shortID)
	buf = append(buf, byte(len(hostLabel)))
	buf = append(buf, hostLabel...)
	buf = append(buf, 5, 'l', 'o', 'c', 'a', 'l', 0)
	binary.BigEndian.PutUint16(buf[rdLenPos:rdLenPos+2], uint16(len(buf)-rdataStart))

	// 3. TXT RR: <instanceLabel>.<svcType> (keys written in canonical sorted order, zero map/sort)
	buf = append(buf, byte(len(instanceLabel)))
	buf = append(buf, instanceLabel...)
	if buf, err = appendDNSName(buf, svcType); err != nil {
		return nil, err
	}
	rdLenPos = appendRRHeader(dnsTypeTXT, dnsClassIN|0x8000)
	rdataStart = len(buf)
	buf = appendTXTKV(buf, "arch", archName)
	buf = appendTXTKV(buf, "host", info.HostID)
	buf = appendTXTKV(buf, "hostname", hostname)
	buf = appendTXTInt(buf, "hport", info.HTTPPort)
	buf = appendTXTKV(buf, "mesh", info.MeshID)
	buf = appendTXTInt(buf, "mesh_peers", info.MeshPeers)
	if info.MeshPort > 0 && info.MeshPort <= 65535 {
		buf = appendTXTInt(buf, "mport", info.MeshPort)
	}
	buf = appendTXTKV(buf, "name", displayName)
	buf = appendTXTKV(buf, "os", osName)
	buf = appendTXTKV(buf, "peer", peerID)
	buf = appendTXTInt(buf, "port", port)
	buf = appendTXTKV(buf, "service", svcKind)
	buf = appendTXTKV(buf, "tier", info.PriorityTier)
	buf = appendTXTKV(buf, "v", "1")
	buf = appendTXTKV(buf, "ver", info.Version)
	if len(buf) == rdataStart {
		buf = append(buf, 0)
	}
	binary.BigEndian.PutUint16(buf[rdLenPos:rdLenPos+2], uint16(len(buf)-rdataStart))

	// 4. A RRs: pebble-<shortID>.local. -> IPv4
	for i := 0; i < ipCount; i++ {
		buf = append(buf, byte(len(hostLabel)))
		buf = append(buf, hostLabel...)
		buf = append(buf, 5, 'l', 'o', 'c', 'a', 'l', 0)
		rdLenPos = appendRRHeader(dnsTypeA, dnsClassIN|0x8000)
		binary.BigEndian.PutUint16(buf[rdLenPos:rdLenPos+2], 4)
		buf = append(buf, ipv4s[i][0], ipv4s[i][1], ipv4s[i][2], ipv4s[i][3])
	}

	return buf, nil
}

// mdnsPacketStateKey is a comparable value key for caching pre-built mDNS packets with 0 allocs.
type mdnsPacketStateKey struct {
	peerID      string
	meshID      string
	hostID      string
	name        string
	hostname    string
	os          string
	arch        string
	service     string
	serviceType string
	version     string
	httpPort    int
	meshPort    int
	meshPeers   int
	ttl         uint32
	ipCount     int
	ips         [8][4]byte
}

func makePacketStateKey(info mesh.LANServiceInfo, ttl uint32) mdnsPacketStateKey {
	k := mdnsPacketStateKey{
		peerID:      info.PeerID,
		meshID:      info.MeshID,
		hostID:      info.HostID,
		name:        info.Name,
		hostname:    info.Hostname,
		os:          info.OS,
		arch:        info.Arch,
		service:     info.Service,
		serviceType: info.ServiceType,
		version:     info.Version,
		httpPort:    info.HTTPPort,
		meshPort:    info.MeshPort,
		meshPeers:   info.MeshPeers,
		ttl:         ttl,
	}
	for _, ip := range info.IPs {
		if ip4 := ip.To4(); ip4 != nil && k.ipCount < len(k.ips) {
			copy(k.ips[k.ipCount][:], ip4)
			k.ipCount++
		}
	}
	return k
}

// mdnsPacketCache memoizes the wire-encoded mDNS response packet so unchanged announcements
// and unicast query replies return a pre-built slice in O(1) with zero allocations.
type mdnsPacketCache struct {
	mu  sync.RWMutex
	key mdnsPacketStateKey
	pkt []byte
	set bool
}

func (c *mdnsPacketCache) Get(info mesh.LANServiceInfo, ttl uint32) ([]byte, error) {
	key := makePacketStateKey(info, ttl)
	c.mu.RLock()
	if c.set && c.key == key {
		pkt := c.pkt
		c.mu.RUnlock()
		return pkt, nil
	}
	c.mu.RUnlock()

	pkt, err := buildMDNSResponsePacketFast(info, ttl)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.key = key
	c.pkt = pkt
	c.set = true
	c.mu.Unlock()
	return pkt, nil
}

// asciiEqualFoldBytes compares two ASCII byte slices case-insensitively with 0 allocations.
func asciiEqualFoldBytes(a []byte, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca == cb {
			continue
		}
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// matchMDNSQueryFast checks whether a raw mDNS query packet asks for our remote-desktop
// service (PTR/SRV/TXT/ANY) or pebble-*.local. (A/ANY), with zero heap allocations.
func matchMDNSQueryFast(pkt []byte, serviceType string) (matched bool, wantsUnicast bool, txID uint16) {
	if len(pkt) < 12 {
		return false, false, 0
	}
	if flags := binary.BigEndian.Uint16(pkt[2:4]); flags&0x8000 != 0 {
		return false, false, 0
	}
	txID = binary.BigEndian.Uint16(pkt[0:2])
	qdCount := int(binary.BigEndian.Uint16(pkt[4:6]))
	if qdCount == 0 {
		return false, false, txID
	}

	// Parse expected service type labels into a fixed stack array (e.g. ["_pebble-remote", "_tcp", "local"]).
	svc := strings.TrimSuffix(normalizeServiceTypeFast(serviceType), ".")
	var svcLabels [4]string
	svcLabelCount := 0
	start := 0
	for i := 0; i <= len(svc); i++ {
		if i == len(svc) || svc[i] == '.' {
			if i > start && svcLabelCount < len(svcLabels) {
				svcLabels[svcLabelCount] = svc[start:i]
				svcLabelCount++
			}
			start = i + 1
		}
	}

	offset := 12
	var qLabels [8][]byte
	for i := 0; i < qdCount; i++ {
		labelCount, next, ok := walkDNSLabels(pkt, offset, qLabels[:])
		if !ok || next+4 > len(pkt) {
			return matched, wantsUnicast, txID
		}
		qtype := binary.BigEndian.Uint16(pkt[next : next+2])
		qclass := binary.BigEndian.Uint16(pkt[next+2 : next+4])
		offset = next + 4

		hit := false
		// Check pebble-*.local. for A/ANY
		if labelCount == 2 &&
			(qtype == dnsTypeA || qtype == dnsTypeANY) &&
			len(qLabels[0]) >= 7 &&
			asciiEqualFoldBytes(qLabels[0][:7], "pebble-") &&
			asciiEqualFoldBytes(qLabels[1], "local") {
			hit = true
		} else if labelCount == svcLabelCount && (qtype == dnsTypePTR || qtype == dnsTypeANY) {
			// Exact match: _pebble-remote._tcp.local.
			eq := true
			for j := 0; j < svcLabelCount; j++ {
				if !asciiEqualFoldBytes(qLabels[j], svcLabels[j]) {
					eq = false
					break
				}
			}
			hit = eq
		} else if labelCount == svcLabelCount+1 && (qtype == dnsTypeSRV || qtype == dnsTypeTXT || qtype == dnsTypeANY) {
			// Instance match: <instance>._pebble-remote._tcp.local.
			eq := true
			for j := 0; j < svcLabelCount; j++ {
				if !asciiEqualFoldBytes(qLabels[j+1], svcLabels[j]) {
					eq = false
					break
				}
			}
			hit = eq
		}

		if hit {
			matched = true
			if qclass&0x8000 != 0 {
				wantsUnicast = true
			}
		}
	}
	return matched, wantsUnicast, txID
}

// walkDNSLabels parses DNS name labels into dst without allocating.
func walkDNSLabels(msg []byte, offset int, dst [][]byte) (count int, nextOffset int, ok bool) {
	if offset < 0 || offset >= len(msg) {
		return 0, offset, false
	}
	cur := offset
	nextOffset = -1
	jumps := 0
	for {
		if cur >= len(msg) {
			return 0, offset, false
		}
		l := int(msg[cur])
		if l == 0 {
			if nextOffset < 0 {
				nextOffset = cur + 1
			}
			return count, nextOffset, true
		}
		if l&0xC0 == 0xC0 {
			if cur+1 >= len(msg) {
				return 0, offset, false
			}
			ptr := int(binary.BigEndian.Uint16(msg[cur:cur+2]) & 0x3FFF)
			if ptr >= len(msg) {
				return 0, offset, false
			}
			if nextOffset < 0 {
				nextOffset = cur + 2
			}
			cur = ptr
			jumps++
			if jumps > 16 {
				return 0, offset, false
			}
			continue
		}
		cur++
		if cur+l > len(msg) {
			return 0, offset, false
		}
		if count < len(dst) {
			dst[count] = msg[cur : cur+l]
		}
		count++
		cur += l
	}
}

func isRemoteDesktopServiceType(svcType string) bool {
	s := normalizeServiceTypeFast(svcType)
	return strings.EqualFold(s, canonicalMDNSServiceType) || strings.EqualFold(s, legacyMDNSServiceType)
}

func serviceTypePriority(svcType string) int {
	s := normalizeServiceTypeFast(svcType)
	switch {
	case strings.EqualFold(s, canonicalMDNSServiceType):
		return 3
	case strings.EqualFold(s, legacyMDNSServiceType):
		return 2
	default:
		return 0
	}
}

// parseMDNSResponseFast parses a raw mDNS response packet for remote-desktop services
// (_pebble-remote._tcp.local. and legacy _pebble-desktop._tcp.local.), filtering out
// unrelated services (including _pebble._tcp.local. bot-hub nodes) and normalizing hostnames.
func parseMDNSResponseFast(pkt []byte, srcIP net.IP) ([]mesh.LANDiscoveredPeer, bool) {
	if len(pkt) < 12 {
		return nil, false
	}
	if flags := binary.BigEndian.Uint16(pkt[2:4]); flags&0x8000 == 0 {
		return nil, false
	}
	qdCount := int(binary.BigEndian.Uint16(pkt[4:6]))
	anCount := int(binary.BigEndian.Uint16(pkt[6:8]))
	nsCount := int(binary.BigEndian.Uint16(pkt[8:10]))
	arCount := int(binary.BigEndian.Uint16(pkt[10:12]))

	offset := 12
	var scratch [8][]byte
	for i := 0; i < qdCount; i++ {
		_, next, ok := walkDNSLabels(pkt, offset, scratch[:])
		if !ok || next+4 > len(pkt) {
			return nil, false
		}
		offset = next + 4
	}

	type parsedInst struct {
		svcType  string
		instName string
		srvHost  string
		port     int
		ttl      uint32
		hasPTR   bool
		peerID   string
		meshID   string
		hostID   string
		name     string
		hostname string
		osName   string
		archName string
		service  string
		version  string
		httpPort int
		meshPort int
		txtPort  int
		peers    int
		hasTXT   bool
	}

	var insts [4]parsedInst
	instCount := 0
	findOrAddInst := func(label, svcType string) *parsedInst {
		for i := 0; i < instCount; i++ {
			if strings.EqualFold(insts[i].instName, label) && strings.EqualFold(insts[i].svcType, svcType) {
				return &insts[i]
			}
		}
		if instCount >= len(insts) {
			return nil
		}
		insts[instCount] = parsedInst{instName: label, svcType: svcType}
		idx := instCount
		instCount++
		return &insts[idx]
	}

	type hostIP struct {
		host string
		ip   [4]byte
	}
	var hostIPs [8]hostIP
	hostIPCount := 0

	matchSvcLabels := func(labels [][]byte) (string, bool) {
		if len(labels) == 3 && asciiEqualFoldBytes(labels[1], "_tcp") && asciiEqualFoldBytes(labels[2], "local") {
			if asciiEqualFoldBytes(labels[0], "_pebble-remote") {
				return canonicalMDNSServiceType, true
			}
			if asciiEqualFoldBytes(labels[0], "_pebble-desktop") {
				return legacyMDNSServiceType, true
			}
		}
		return "", false
	}

	totalRR := anCount + nsCount + arCount
	for i := 0; i < totalRR; i++ {
		nLabels, next, ok := walkDNSLabels(pkt, offset, scratch[:])
		if !ok || next+10 > len(pkt) {
			break
		}
		rrType := binary.BigEndian.Uint16(pkt[next : next+2])
		ttl := binary.BigEndian.Uint32(pkt[next+4 : next+8])
		rdLen := int(binary.BigEndian.Uint16(pkt[next+8 : next+10]))
		rdataStart := next + 10
		if rdataStart+rdLen > len(pkt) {
			break
		}
		offset = rdataStart + rdLen

		switch rrType {
		case dnsTypePTR:
			if nLabels == 3 {
				if svcType, okSvc := matchSvcLabels(scratch[:3]); okSvc {
					var targetLabels [8][]byte
					tn, _, tok := walkDNSLabels(pkt, rdataStart, targetLabels[:])
					if tok && tn == 4 {
						if inst := findOrAddInst(string(targetLabels[0]), svcType); inst != nil {
							inst.hasPTR = true
							inst.ttl = ttl
						}
					}
				}
			}
		case dnsTypeSRV:
			if nLabels == 4 && rdLen >= 6 {
				if svcType, okSvc := matchSvcLabels(scratch[1:4]); okSvc {
					port := int(binary.BigEndian.Uint16(pkt[rdataStart+4 : rdataStart+6]))
					var targetLabels [8][]byte
					tn, _, tok := walkDNSLabels(pkt, rdataStart+6, targetLabels[:])
					if tok && tn >= 1 {
						if inst := findOrAddInst(string(scratch[0]), svcType); inst != nil {
							inst.port = port
							inst.srvHost = string(targetLabels[0])
						}
					}
				}
			}
		case dnsTypeTXT:
			if nLabels == 4 {
				if svcType, okSvc := matchSvcLabels(scratch[1:4]); okSvc {
					if inst := findOrAddInst(string(scratch[0]), svcType); inst != nil {
						inst.hasTXT = true
						rdata := pkt[rdataStart : rdataStart+rdLen]
						for pos := 0; pos < len(rdata); {
							l := int(rdata[pos])
							pos++
							if l == 0 {
								continue
							}
							if pos+l > len(rdata) {
								break
							}
							entry := rdata[pos : pos+l]
							pos += l
							eq := bytes.IndexByte(entry, '=')
							if eq <= 0 {
								continue
							}
							k := entry[:eq]
							v := bytes.TrimSpace(entry[eq+1:])
							switch {
							case asciiEqualFoldBytes(k, "peer"):
								inst.peerID = string(v)
							case asciiEqualFoldBytes(k, "mesh"):
								inst.meshID = string(v)
							case asciiEqualFoldBytes(k, "host"):
								inst.hostID = string(v)
							case asciiEqualFoldBytes(k, "name"):
								inst.name = string(v)
							case asciiEqualFoldBytes(k, "hostname"):
								inst.hostname = string(v)
							case asciiEqualFoldBytes(k, "os"):
								inst.osName = string(v)
							case asciiEqualFoldBytes(k, "arch"):
								inst.archName = string(v)
							case asciiEqualFoldBytes(k, "service"):
								inst.service = string(v)
							case asciiEqualFoldBytes(k, "ver"):
								inst.version = string(v)
							case asciiEqualFoldBytes(k, "hport"):
								inst.httpPort = parseSmallASCIIInt(v)
							case asciiEqualFoldBytes(k, "mport"):
								inst.meshPort = parseSmallASCIIInt(v)
							case asciiEqualFoldBytes(k, "port"):
								inst.txtPort = parseSmallASCIIInt(v)
							case asciiEqualFoldBytes(k, "mesh_peers"):
								inst.peers = parseSmallASCIIInt(v)
							}
						}
					}
				}
			}
		case dnsTypeA:
			if nLabels >= 1 && rdLen == 4 && hostIPCount < len(hostIPs) {
				hostIPs[hostIPCount].host = string(scratch[0])
				copy(hostIPs[hostIPCount].ip[:], pkt[rdataStart:rdataStart+4])
				hostIPCount++
			}
		}
	}

	if instCount == 0 {
		return nil, false
	}

	out := make([]mesh.LANDiscoveredPeer, 0, instCount)
	for i := 0; i < instCount; i++ {
		inst := &insts[i]
		if !inst.hasTXT || (inst.hasPTR && inst.ttl == 0) {
			continue
		}
		if inst.service != "" && !strings.EqualFold(inst.service, AppName) {
			continue
		}
		if inst.peerID == "" {
			continue
		}
		httpPort := inst.httpPort
		if httpPort <= 0 && inst.txtPort > 0 {
			httpPort = inst.txtPort
		}
		if httpPort <= 0 && inst.port > 0 {
			httpPort = inst.port
		}
		if httpPort <= 0 || httpPort > 65535 {
			continue
		}

		var addrs []string
		for j := 0; j < hostIPCount; j++ {
			if inst.srvHost != "" && strings.EqualFold(hostIPs[j].host, inst.srvHost) {
				addrs = append(addrs, formatIPv4Port(hostIPs[j].ip, httpPort))
			}
		}
		if len(addrs) == 0 && srcIP != nil {
			if ip4 := srcIP.To4(); ip4 != nil {
				var raw [4]byte
				copy(raw[:], ip4)
				addrs = append(addrs, formatIPv4Port(raw, httpPort))
			}
		}
		if len(addrs) == 0 {
			continue
		}

		cleanName := cleanLANHostname(inst.name)
		if cleanName == "" {
			cleanName = cleanLANHostname(inst.hostname)
		}
		if cleanName == "" {
			cleanName = cleanLANHostname(inst.instName)
		}
		cleanHost := cleanLANHostname(inst.hostname)
		if cleanHost == "" {
			cleanHost = cleanName
		}

		out = append(out, mesh.LANDiscoveredPeer{
			PeerID:      inst.peerID,
			MeshID:      inst.meshID,
			HostID:      cleanLANHostname(inst.hostID),
			Name:        cleanName,
			Hostname:    cleanHost,
			OS:          inst.osName,
			Arch:        inst.archName,
			Service:     inst.service,
			ServiceType: inst.svcType,
			MeshPort:    inst.meshPort,
			HTTPPort:    httpPort,
			MeshPeers:   inst.peers,
			Version:     inst.version,
			Addrs:       addrs,
		})
	}
	return out, len(out) > 0
}

func parseSmallASCIIInt(b []byte) int {
	if len(b) == 0 || len(b) > 6 {
		return 0
	}
	n := 0
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func formatIPv4Port(ip [4]byte, port int) string {
	var b [24]byte
	buf := b[:0]
	buf = strconv.AppendInt(buf, int64(ip[0]), 10)
	buf = append(buf, '.')
	buf = strconv.AppendInt(buf, int64(ip[1]), 10)
	buf = append(buf, '.')
	buf = strconv.AppendInt(buf, int64(ip[2]), 10)
	buf = append(buf, '.')
	buf = strconv.AppendInt(buf, int64(ip[3]), 10)
	buf = append(buf, ':')
	buf = strconv.AppendInt(buf, int64(port), 10)
	return string(buf)
}

// deduplicateLANPeers merges duplicate LAN announcements for the same remote-desktop host
// across _pebble-remote._tcp.local., _pebble-desktop._tcp.local., and Bonjour "(2)" conflict
// instances, strictly excluding _pebble._tcp.local. bot-hub nodes.
func deduplicateLANPeers(input []mesh.LANDiscoveredPeer) []mesh.LANDiscoveredPeer {
	if len(input) == 0 {
		return nil
	}
	filtered := make([]mesh.LANDiscoveredPeer, 0, len(input))
	for _, p := range input {
		if !isRemoteDesktopServiceType(p.ServiceType) {
			continue
		}
		if p.Service != "" && !strings.EqualFold(strings.TrimSpace(p.Service), AppName) {
			continue
		}
		p.Name = cleanLANHostname(p.Name)
		p.Hostname = cleanLANHostname(p.Hostname)
		if p.Name == "" {
			p.Name = p.Hostname
		}
		if p.Hostname == "" {
			p.Hostname = p.Name
		}
		filtered = append(filtered, p)
	}
	if len(filtered) == 0 {
		return nil
	}

	sort.SliceStable(filtered, func(i, j int) bool {
		pi, pj := serviceTypePriority(filtered[i].ServiceType), serviceTypePriority(filtered[j].ServiceType)
		if pi != pj {
			return pi > pj
		}
		return strings.ToLower(filtered[i].Name) < strings.ToLower(filtered[j].Name)
	})

	result := make([]mesh.LANDiscoveredPeer, 0, len(filtered))
	byPeerID := make(map[string]int, len(filtered))
	byAddr := make(map[string]int, len(filtered))
	byName := make(map[string]int, len(filtered))

	for _, p := range filtered {
		peerKey := strings.ToLower(strings.TrimSpace(p.PeerID))
		nameKey := strings.ToLower(strings.TrimSpace(p.Name))

		idx := -1
		if peerKey != "" {
			if existing, ok := byPeerID[peerKey]; ok {
				idx = existing
			}
		}
		if idx < 0 {
			for _, a := range p.Addrs {
				ak := strings.ToLower(strings.TrimSpace(a))
				if ak != "" {
					if existing, ok := byAddr[ak]; ok {
						idx = existing
						break
					}
				}
			}
		}
		if idx < 0 && nameKey != "" {
			if existing, ok := byName[nameKey]; ok {
				idx = existing
			}
		}

		if idx >= 0 {
			dst := &result[idx]
			if dst.PeerID == "" && p.PeerID != "" {
				dst.PeerID = p.PeerID
			}
			if dst.MeshID == "" && p.MeshID != "" {
				dst.MeshID = p.MeshID
			}
			if dst.HTTPPort == 0 && p.HTTPPort > 0 {
				dst.HTTPPort = p.HTTPPort
			}
			for _, a := range p.Addrs {
				ak := strings.ToLower(strings.TrimSpace(a))
				if ak == "" {
					continue
				}
				exists := false
				for _, cur := range dst.Addrs {
					if strings.EqualFold(cur, a) {
						exists = true
						break
					}
				}
				if !exists {
					dst.Addrs = append(dst.Addrs, a)
				}
				byAddr[ak] = idx
			}
			if peerKey != "" {
				byPeerID[peerKey] = idx
			}
			if nameKey != "" {
				byName[nameKey] = idx
			}
		} else {
			idx = len(result)
			cp := p
			if len(p.Addrs) > 0 {
				cp.Addrs = append([]string(nil), p.Addrs...)
			}
			result = append(result, cp)
			if peerKey != "" {
				byPeerID[peerKey] = idx
			}
			if nameKey != "" {
				byName[nameKey] = idx
			}
			for _, a := range cp.Addrs {
				if ak := strings.ToLower(strings.TrimSpace(a)); ak != "" {
					byAddr[ak] = idx
				}
			}
		}
	}

	return result
}

// buildNativeDNSSDArgs builds the /usr/bin/dns-sd -R argument list for macOS native Bonjour.
func buildNativeDNSSDArgs(info mesh.LANServiceInfo) ([]string, string, bool) {
	port := info.HTTPPort
	if port <= 0 || port > 65535 {
		return nil, "", false
	}
	instanceLabel := sanitizeInstanceLabel(info)
	regType := mdnsRegTypeFast(info.ServiceType)

	displayName := cleanLANHostname(info.Name)
	if displayName == "" {
		displayName = instanceLabel
	}
	hostname := cleanLANHostname(info.Hostname)
	if hostname == "" {
		hostname = displayName
	}
	osName := strings.TrimSpace(info.OS)
	if osName == "" {
		osName = runtime.GOOS
	}
	archName := strings.TrimSpace(info.Arch)
	if archName == "" {
		archName = runtime.GOARCH
	}
	svcKind := strings.TrimSpace(info.Service)
	if svcKind == "" {
		svcKind = AppName
	}

	args := make([]string, 0, 18)
	args = append(args, "-R", instanceLabel, regType, "local", strconv.Itoa(port))
	addKV := func(k, v string) {
		v = strings.TrimSpace(v)
		if v != "" {
			args = append(args, k+"="+v)
		}
	}
	addKV("arch", archName)
	addKV("host", info.HostID)
	addKV("hostname", hostname)
	addKV("hport", strconv.Itoa(port))
	addKV("mesh", info.MeshID)
	if info.MeshPeers > 0 {
		addKV("mesh_peers", strconv.Itoa(info.MeshPeers))
	}
	addKV("name", displayName)
	addKV("os", osName)
	addKV("peer", info.PeerID)
	addKV("port", strconv.Itoa(port))
	addKV("service", svcKind)
	addKV("v", "1")
	addKV("ver", info.Version)

	return args, strings.Join(args, "\x1f"), true
}

// LANAdvertiser manages LAN mDNS/Bonjour discovery advertisement for pebble-remote-desktop.
// On macOS, it uses ONLY native /usr/bin/dns-sd (mDNSResponder) without opening a competing
// raw UDP 5353 socket, eliminating Bonjour "(2)" name conflicts. On Linux/Windows (or fallback),
// it serves cached pre-built mDNS packets with zero-alloc query matching.
type LANAdvertiser struct {
	infoFn func() (mesh.LANServiceInfo, bool)
	cache  mdnsPacketCache

	mu        sync.Mutex
	mode      string // "native-bonjour" or "udp-5353"
	nativeSig string
	nativeCmd *exec.Cmd
	conn      *net.UDPConn
	mcast     *net.UDPAddr
	cancel    context.CancelFunc
	done      chan struct{}
	closed    bool
}

// Mode returns the active advertisement transport ("native-bonjour" or "udp-5353").
func (a *LANAdvertiser) Mode() string {
	if a == nil {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.mode
}

// StartLANAdvertiser starts mDNS/Bonjour LAN discovery advertisement for this server
// when listening on a non-loopback address. Returns nil, nil if bound to loopback only.
func (s *Server) StartLANAdvertiser() (*LANAdvertiser, error) {
	if s == nil || isLoopbackListenAddr(s.listenAddr) {
		return nil, nil
	}
	return startLANAdvertiser(s.buildLANServiceInfo, runtime.GOOS == "darwin")
}

func startLANAdvertiser(infoFn func() (mesh.LANServiceInfo, bool), preferNativeDarwin bool) (*LANAdvertiser, error) {
	if infoFn == nil {
		return nil, errors.New("info provider is required")
	}

	// On macOS, prefer native /usr/bin/dns-sd exclusively so we NEVER double-register
	// alongside raw UDP 5353 (which causes mDNSResponder to rename instances to "(2)").
	if preferNativeDarwin {
		if _, err := exec.LookPath("/usr/bin/dns-sd"); err == nil {
			ctx, cancel := context.WithCancel(context.Background())
			adv := &LANAdvertiser{
				infoFn: infoFn,
				mode:   "native-bonjour",
				cancel: cancel,
				done:   make(chan struct{}),
			}
			adv.syncNativeBonjour()
			go adv.nativeLoop(ctx)
			return adv, nil
		}
	}

	// Non-darwin (or darwin without dns-sd): fast cached UDP 5353 multicast responder.
	mcast := &net.UDPAddr{IP: net.ParseIP(mdnsMulticastIP4), Port: mdnsPort}
	conn, err := net.ListenMulticastUDP("udp4", nil, mcast)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	adv := &LANAdvertiser{
		infoFn: infoFn,
		mode:   "udp-5353",
		conn:   conn,
		mcast:  mcast,
		cancel: cancel,
		done:   make(chan struct{}),
	}
	go adv.udpLoop(ctx)
	return adv, nil
}

func (a *LANAdvertiser) syncNativeBonjour() {
	info, ok := a.infoFn()
	if !ok {
		return
	}
	args, sig, ok := buildNativeDNSSDArgs(info)
	if !ok {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || sig == a.nativeSig {
		return
	}
	a.stopNativeLocked()
	cmd := exec.Command("/usr/bin/dns-sd", args...)
	if err := cmd.Start(); err == nil {
		a.nativeCmd = cmd
		a.nativeSig = sig
	}
}

func (a *LANAdvertiser) stopNativeLocked() {
	if a.nativeCmd != nil && a.nativeCmd.Process != nil {
		_ = a.nativeCmd.Process.Kill()
		_ = a.nativeCmd.Wait()
	}
	a.nativeCmd = nil
	a.nativeSig = ""
}

func (a *LANAdvertiser) nativeLoop(ctx context.Context) {
	defer close(a.done)
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.syncNativeBonjour()
		}
	}
}

func (a *LANAdvertiser) announceUDP(ttl uint32) {
	info, ok := a.infoFn()
	if !ok {
		return
	}
	if len(info.IPs) == 0 {
		info.IPs = mesh.CollectLANIPv4s()
	}
	pkt, err := a.cache.Get(info, ttl)
	if err != nil || len(pkt) == 0 {
		return
	}
	_, _ = a.conn.WriteToUDP(pkt, a.mcast)
}

func (a *LANAdvertiser) replyUnicastUDP(dst *net.UDPAddr, txID uint16, scratch []byte) []byte {
	if dst == nil {
		return scratch
	}
	info, ok := a.infoFn()
	if !ok {
		return scratch
	}
	if len(info.IPs) == 0 {
		info.IPs = mesh.CollectLANIPv4s()
	}
	pkt, err := a.cache.Get(info, mdnsDefaultTTL)
	if err != nil || len(pkt) < 12 {
		return scratch
	}
	if dst.Port != mdnsPort && txID != 0 {
		scratch = append(scratch[:0], pkt...)
		binary.BigEndian.PutUint16(scratch[0:2], txID)
		_, _ = a.conn.WriteToUDP(scratch, dst)
		return scratch
	}
	_, _ = a.conn.WriteToUDP(pkt, dst)
	return scratch
}

func (a *LANAdvertiser) udpLoop(ctx context.Context) {
	defer close(a.done)
	a.announceUDP(mdnsDefaultTTL)

	announceTicker := time.NewTicker(30 * time.Second)
	defer announceTicker.Stop()

	go func() {
		for _, delay := range []time.Duration{100 * time.Millisecond, 300 * time.Millisecond} {
			t := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
				a.announceUDP(mdnsDefaultTTL)
			}
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-announceTicker.C:
				a.announceUDP(mdnsDefaultTTL)
			}
		}
	}()

	buf := make([]byte, 4096)
	replyScratch := make([]byte, 0, 512)
	for {
		_ = a.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, src, err := a.conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return
		}
		if n > 0 {
			if matched, wantsUnicast, txID := matchMDNSQueryFast(buf[:n], canonicalMDNSServiceType); matched {
				a.announceUDP(mdnsDefaultTTL)
				if src != nil && (wantsUnicast || src.Port != mdnsPort) {
					replyScratch = a.replyUnicastUDP(src, txID, replyScratch)
				}
			}
		}
	}
}

// Close stops LAN advertisement cleanly (sending a TTL=0 goodbye for UDP mode or
// terminating the native dns-sd registration process on macOS).
func (a *LANAdvertiser) Close() error {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil
	}
	a.closed = true
	mode := a.mode
	if mode == "native-bonjour" {
		a.stopNativeLocked()
	}
	conn := a.conn
	a.mu.Unlock()

	if mode == "udp-5353" && conn != nil {
		a.announceUDP(0)
	}
	a.cancel()
	var err error
	if conn != nil {
		err = conn.Close()
	}
	<-a.done
	return err
}
