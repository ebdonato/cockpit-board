package launcher

import (
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
)

// NetInterface is a minimal, testable representation of a host network adapter.
type NetInterface struct {
	Name  string
	Flags net.Flags
	Addrs []net.IP
}

// InterfaceProvider enumerates host network interfaces.
type InterfaceProvider func() ([]NetInterface, error)

// SystemInterfaceProvider reads network interfaces from the operating system.
func SystemInterfaceProvider() ([]NetInterface, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]NetInterface, 0, len(ifaces))
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		var ips []net.IP
		for _, a := range addrs {
			switch v := a.(type) {
			case *net.IPNet:
				ips = append(ips, v.IP)
			case *net.IPAddr:
				ips = append(ips, v.IP)
			}
		}
		out = append(out, NetInterface{
			Name:  iface.Name,
			Flags: iface.Flags,
			Addrs: ips,
		})
	}
	return out, nil
}

// NetworkCandidate describes a detected private IPv4 candidate scored by the anti-VPN heuristic.
type NetworkCandidate struct {
	IP            string `json:"ip"`
	InterfaceName string `json:"interfaceName"`
	Kind          string `json:"kind"` // "lan" | "vpn" | "virtual"
	Score         int    `json:"score"`
	Recommended   bool   `json:"recommended"`
}

// NetworkStatus represents the current LAN IPv4 selection, offline state, and warnings.
type NetworkStatus struct {
	ActiveIP       string             `json:"activeIp"`
	PlayURL        string             `json:"playUrl"`
	LocalPlayURL   string             `json:"localPlayUrl"`
	LANURLs        []string           `json:"lanUrls"`
	Port           int                `json:"port"`
	Offline        bool               `json:"offline"`
	ManualOverride bool               `json:"manualOverride"`
	IPLost         bool               `json:"ipLost"`
	IPLostWarning  string             `json:"ipLostWarning,omitempty"`
	VPNDetected    bool               `json:"vpnDetected"`
	VPNInterfaces  []string           `json:"vpnInterfaces"`
	VPNWarning     string             `json:"vpnWarning,omitempty"`
	Candidates     []NetworkCandidate `json:"candidates"`
}

// NetworkManager tracks active LAN IPv4 selection, anti-VPN heuristics, manual overrides,
// lost-IP detection, and offline recovery in a thread-safe manner.
type NetworkManager struct {
	mu       sync.RWMutex
	port     int
	provider InterfaceProvider
	status   NetworkStatus
}

// NewNetworkManager creates a NetworkManager and runs an initial interface discovery.
// If explicitIP is non-empty, it pins ActiveIP as a manual override.
func NewNetworkManager(port int, explicitIP string, provider InterfaceProvider) *NetworkManager {
	if port <= 0 {
		port = DefaultPort
	}
	if provider == nil {
		provider = SystemInterfaceProvider
	}
	nm := &NetworkManager{
		port:     port,
		provider: provider,
	}
	nm.init(strings.TrimSpace(explicitIP))
	return nm
}

func (m *NetworkManager) init(explicitIP string) {
	ifaces, _ := m.provider()
	candidates, vpnIfaces := scanInterfaces(ifaces)

	m.mu.Lock()
	defer m.mu.Unlock()

	st := NetworkStatus{
		Port:          m.port,
		LocalPlayURL:  fmt.Sprintf("http://localhost:%d/play", m.port),
		Candidates:    candidates,
		VPNDetected:   len(vpnIfaces) > 0,
		VPNInterfaces: vpnIfaces,
	}
	if st.VPNDetected {
		st.VPNWarning = formatVPNWarning(vpnIfaces)
	}

	if explicitIP != "" {
		st.ManualOverride = true
		st.ActiveIP = explicitIP
		st.Offline = false
	} else {
		if best, ok := bestLANCandidate(candidates); ok {
			st.ActiveIP = best.IP
			st.Offline = false
		} else {
			st.ActiveIP = ""
			st.Offline = true
		}
	}

	finalizeURLs(&st)
	m.status = st
}

// Status returns a thread-safe copy of the current NetworkStatus.
func (m *NetworkManager) Status() NetworkStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneNetworkStatus(m.status)
}

// Refresh re-scans host interfaces, updating candidates, offline recovery, VPN status,
// and lost-IP warnings. Returns the updated status and whether activeIp/offline/playUrl changed.
func (m *NetworkManager) Refresh() (NetworkStatus, bool) {
	ifaces, _ := m.provider()
	candidates, vpnIfaces := scanInterfaces(ifaces)

	m.mu.Lock()
	defer m.mu.Unlock()

	prev := m.status
	next := NetworkStatus{
		Port:           m.port,
		LocalPlayURL:   fmt.Sprintf("http://localhost:%d/play", m.port),
		ManualOverride: prev.ManualOverride,
		Candidates:     candidates,
		VPNDetected:    len(vpnIfaces) > 0,
		VPNInterfaces:  vpnIfaces,
	}
	if next.VPNDetected {
		next.VPNWarning = formatVPNWarning(vpnIfaces)
	}

	if prev.ManualOverride {
		next.ActiveIP = prev.ActiveIP
		next.Offline = prev.ActiveIP == ""
		if prev.ActiveIP != "" && !hasCandidateIP(candidates, prev.ActiveIP) {
			next.IPLost = true
			next.IPLostWarning = fmt.Sprintf(
				"O IP selecionado manualmente (%s) não está mais ativo nas interfaces de rede. Selecione outro IP candidato ou volte para Automático.",
				prev.ActiveIP,
			)
		}
	} else {
		if best, ok := bestLANCandidate(candidates); ok {
			next.ActiveIP = best.IP
			next.Offline = false
			if prev.ActiveIP != "" && prev.ActiveIP != best.IP && !hasCandidateIP(candidates, prev.ActiveIP) {
				next.IPLost = true
				next.IPLostWarning = fmt.Sprintf(
					"O IP anterior (%s) deixou de estar disponível; o QR code foi atualizado automaticamente para %s.",
					prev.ActiveIP,
					best.IP,
				)
			}
		} else {
			next.ActiveIP = ""
			next.Offline = true
			if prev.ActiveIP != "" {
				next.IPLost = true
				next.IPLostWarning = fmt.Sprintf(
					"O IP de rede local (%s) foi perdido. A Sala continua operando em modo offline.",
					prev.ActiveIP,
				)
			}
		}
	}

	finalizeURLs(&next)
	changed := prev.ActiveIP != next.ActiveIP || prev.Offline != next.Offline || prev.PlayURL != next.PlayURL
	m.status = next
	return cloneNetworkStatus(next), changed
}

// SelectIP manually pins an IPv4 address for the QR code, or restores automatic anti-VPN selection
// when ip is empty ("" or "auto").
func (m *NetworkManager) SelectIP(ip string) (NetworkStatus, error) {
	trimmed := strings.TrimSpace(ip)
	auto := trimmed == "" || strings.EqualFold(trimmed, "auto")
	var validIP string
	if !auto {
		parsed, err := parseIPv4(trimmed)
		if err != nil {
			return NetworkStatus{}, err
		}
		validIP = parsed
	}

	ifaces, _ := m.provider()
	candidates, vpnIfaces := scanInterfaces(ifaces)

	m.mu.Lock()
	defer m.mu.Unlock()

	next := NetworkStatus{
		Port:          m.port,
		LocalPlayURL:  fmt.Sprintf("http://localhost:%d/play", m.port),
		Candidates:    candidates,
		VPNDetected:   len(vpnIfaces) > 0,
		VPNInterfaces: vpnIfaces,
	}
	if next.VPNDetected {
		next.VPNWarning = formatVPNWarning(vpnIfaces)
	}

	if auto {
		next.ManualOverride = false
		if best, ok := bestLANCandidate(candidates); ok {
			next.ActiveIP = best.IP
			next.Offline = false
		} else {
			next.ActiveIP = ""
			next.Offline = true
		}
	} else {
		next.ManualOverride = true
		next.ActiveIP = validIP
		next.Offline = false
		if !hasCandidateIP(candidates, validIP) {
			next.IPLost = true
			next.IPLostWarning = fmt.Sprintf(
				"O IP informado (%s) não corresponde a uma interface ativa detectada no momento.",
				validIP,
			)
		}
	}

	finalizeURLs(&next)
	m.status = next
	return cloneNetworkStatus(next), nil
}

func finalizeURLs(st *NetworkStatus) {
	urls := make([]string, 0, len(st.Candidates)+1)
	seen := make(map[string]struct{})
	if st.ActiveIP != "" {
		u := fmt.Sprintf("http://%s:%d", st.ActiveIP, st.Port)
		urls = append(urls, u)
		seen[st.ActiveIP] = struct{}{}
	}
	for _, c := range st.Candidates {
		if c.Kind != "lan" {
			continue
		}
		if _, ok := seen[c.IP]; ok {
			continue
		}
		seen[c.IP] = struct{}{}
		urls = append(urls, fmt.Sprintf("http://%s:%d", c.IP, st.Port))
	}
	st.LANURLs = urls

	if !st.Offline && st.ActiveIP != "" {
		st.PlayURL = fmt.Sprintf("http://%s:%d/play", st.ActiveIP, st.Port)
	} else {
		st.PlayURL = st.LocalPlayURL
	}
}

func bestLANCandidate(candidates []NetworkCandidate) (NetworkCandidate, bool) {
	for _, c := range candidates {
		if c.Kind == "lan" {
			return c, true
		}
	}
	return NetworkCandidate{}, false
}

func hasCandidateIP(candidates []NetworkCandidate, ip string) bool {
	for _, c := range candidates {
		if c.IP == ip {
			return true
		}
	}
	return false
}

func formatVPNWarning(ifaces []string) string {
	return fmt.Sprintf(
		"VPN ativa detectada (%s). O Cockpit Digital priorizou a interface de rede local (LAN); caso celulares não conectem, desative a VPN temporariamente ou troque o IP abaixo.",
		strings.Join(ifaces, ", "),
	)
}

func scanInterfaces(ifaces []NetInterface) ([]NetworkCandidate, []string) {
	byIP := make(map[string]NetworkCandidate)
	vpnSeen := make(map[string]struct{})
	var vpnIfaces []string

	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}

		kind := classifyInterface(iface.Name, iface.Flags)
		hasActiveNonLoopbackIPv4 := false

		for _, rawIP := range iface.Addrs {
			ip4 := rawIP.To4()
			if ip4 == nil {
				continue
			}
			if ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsLinkLocalMulticast() || ip4.IsUnspecified() || ip4.IsMulticast() {
				continue
			}
			hasActiveNonLoopbackIPv4 = true

			// Only RFC 1918 private IPv4 addresses are eligible as LAN QR candidates.
			if !ip4.IsPrivate() {
				continue
			}

			score := scoreCandidate(ip4, iface.Name, kind)
			cand := NetworkCandidate{
				IP:            ip4.String(),
				InterfaceName: iface.Name,
				Kind:          kind,
				Score:         score,
			}
			if prev, exists := byIP[cand.IP]; !exists || cand.Score > prev.Score {
				byIP[cand.IP] = cand
			}
		}

		if kind == "vpn" && hasActiveNonLoopbackIPv4 {
			if _, ok := vpnSeen[iface.Name]; !ok {
				vpnSeen[iface.Name] = struct{}{}
				vpnIfaces = append(vpnIfaces, iface.Name)
			}
		}
	}

	sort.Strings(vpnIfaces)
	if vpnIfaces == nil {
		vpnIfaces = []string{}
	}

	candidates := make([]NetworkCandidate, 0, len(byIP))
	for _, c := range byIP {
		candidates = append(candidates, c)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Score != candidates[j].Score {
			return candidates[i].Score > candidates[j].Score
		}
		return candidates[i].IP < candidates[j].IP
	})
	for i := range candidates {
		if candidates[i].Kind == "lan" {
			candidates[i].Recommended = true
			break
		}
	}
	return candidates, vpnIfaces
}

func classifyInterface(name string, flags net.Flags) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	tokens := splitIfaceTokens(lower)

	if isVPNInterface(lower, tokens, flags) {
		return "vpn"
	}
	if isVirtualInterface(lower, tokens) {
		return "virtual"
	}
	return "lan"
}

func splitIfaceTokens(lower string) []string {
	return strings.FieldsFunc(lower, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
}

func isVPNInterface(lower string, tokens []string, flags net.Flags) bool {
	if flags&net.FlagPointToPoint != 0 {
		return true
	}
	vpnSubstrings := []string{
		"wireguard", "tailscale", "zerotier", "openvpn", "nordlynx",
		"mullvad", "protonvpn", "anyconnect", "cscotun", "hamachi",
		"radmin", "cloudflare", "warp", "ipsec", "vpn", "wintun", "tun", "tap",
	}
	for _, tok := range tokens {
		for _, kw := range vpnSubstrings {
			if tok == kw {
				return true
			}
		}
		if hasNumberedPrefix(tok, "tun", "utun", "tap", "wg", "ts", "zt", "ppp", "gp", "gpd") {
			return true
		}
		if strings.HasPrefix(tok, "tailscale") || strings.HasPrefix(tok, "wireguard") || strings.HasPrefix(tok, "zerotier") || strings.HasPrefix(tok, "openvpn") || strings.HasPrefix(tok, "nordlynx") {
			return true
		}
	}
	return strings.Contains(lower, "vpn") || strings.Contains(lower, "wireguard") || strings.Contains(lower, "tailscale") || strings.Contains(lower, "zerotier")
}

func isVirtualInterface(lower string, tokens []string) bool {
	if strings.Contains(lower, "vethernet") ||
		strings.Contains(lower, "hyper-v") ||
		strings.Contains(lower, "vmware") ||
		strings.Contains(lower, "virtualbox") ||
		strings.Contains(lower, "host-only") ||
		strings.Contains(lower, "docker") ||
		strings.HasPrefix(lower, "br-") {
		return true
	}
	virtualExact := map[string]struct{}{
		"wsl": {}, "veth": {}, "docker": {}, "docker0": {}, "podman": {},
		"vmware": {}, "virtualbox": {}, "vbox": {}, "vboxnet": {},
		"virbr": {}, "virbr0": {}, "lxc": {}, "lxd": {}, "lxdbr0": {},
		"cni": {}, "cni0": {}, "flannel": {}, "kube": {}, "dummy": {},
		"teredo": {}, "isatap": {}, "loopback": {}, "bridge": {}, "bridge0": {},
	}
	for _, tok := range tokens {
		if _, ok := virtualExact[tok]; ok {
			return true
		}
		if hasNumberedPrefix(tok, "veth", "vmnet", "vboxnet", "virbr", "docker", "cni", "awdl", "llw", "anpi", "utun", "dummy") {
			return true
		}
	}
	return false
}

func hasNumberedPrefix(tok string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(tok, p) && len(tok) > len(p) {
			rest := tok[len(p):]
			if rest[0] >= '0' && rest[0] <= '9' {
				return true
			}
		}
	}
	return false
}

func scoreCandidate(ip4 net.IP, ifaceName, kind string) int {
	score := 0
	switch {
	case ip4[0] == 192 && ip4[1] == 168:
		score += 100
	case ip4[0] == 10:
		score += 80
	case ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31:
		score += 60
	}

	switch kind {
	case "vpn":
		score -= 200
	case "virtual":
		score -= 220
	case "lan":
		lower := strings.ToLower(ifaceName)
		switch {
		case strings.Contains(lower, "wi-fi") || strings.Contains(lower, "wifi") ||
			strings.HasPrefix(lower, "wlan") || strings.HasPrefix(lower, "wlp") ||
			strings.HasPrefix(lower, "wlo") || lower == "en0":
			score += 25
		case strings.Contains(lower, "ethernet") || strings.HasPrefix(lower, "eth") ||
			strings.HasPrefix(lower, "enp") || strings.HasPrefix(lower, "eno") ||
			strings.HasPrefix(lower, "ens") || lower == "en1":
			score += 20
		}
	}

	return score
}

func cloneNetworkStatus(st NetworkStatus) NetworkStatus {
	cp := st
	cp.LANURLs = append([]string{}, st.LANURLs...)
	cp.VPNInterfaces = append([]string{}, st.VPNInterfaces...)
	cp.Candidates = append([]NetworkCandidate{}, st.Candidates...)
	return cp
}
