package launcher_test

import (
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/launcher"
)

func makeIface(name string, flags net.Flags, ips ...string) launcher.NetInterface {
	out := launcher.NetInterface{Name: name, Flags: flags}
	for _, s := range ips {
		if ip := net.ParseIP(s); ip != nil {
			out.Addrs = append(out.Addrs, ip)
		}
	}
	return out
}

func TestNetworkHeuristicPenalizesVPNAndVirtualAdaptersAndIgnoresLinkLocal(t *testing.T) {
	up := net.FlagUp | net.FlagBroadcast
	ifaces := []launcher.NetInterface{
		makeIface("lo", net.FlagUp|net.FlagLoopback, "127.0.0.1"),
		makeIface("tun0", net.FlagUp|net.FlagPointToPoint, "10.8.0.2"),
		makeIface("wg0", net.FlagUp|net.FlagPointToPoint, "192.168.99.2"),
		makeIface("tailscale0", net.FlagUp|net.FlagPointToPoint, "100.64.0.12"),
		makeIface("docker0", up, "172.17.0.1"),
		makeIface("vEthernet (WSL)", up, "172.24.16.1"),
		makeIface("vEthernet (Default Switch)", up, "172.20.80.1"),
		makeIface("VMware Network Adapter VMnet8", up, "192.168.184.1"),
		makeIface("VirtualBox Host-Only Network", up, "192.168.56.1"),
		makeIface("eth0", up, "169.254.12.34"), // link-local MUST be ignored
		makeIface("en1", net.FlagBroadcast, "192.168.1.99"), // down MUST be ignored
		makeIface("Wi-Fi", up, "fe80::1", "192.168.1.50"),
		makeIface("Ethernet", up, "10.0.0.25"),
	}

	nm := launcher.NewNetworkManager(8080, "", func() ([]launcher.NetInterface, error) {
		return ifaces, nil
	})
	st := nm.Status()

	if st.Offline {
		t.Fatalf("expected online status, got offline: %+v", st)
	}
	if st.ActiveIP != "192.168.1.50" {
		t.Fatalf("expected physical Wi-Fi 192.168.1.50 to win over VPN/virtual adapters, got %q (candidates: %+v)", st.ActiveIP, st.Candidates)
	}
	if st.PlayURL != "http://192.168.1.50:8080/play" {
		t.Errorf("expected PlayURL http://192.168.1.50:8080/play, got %q", st.PlayURL)
	}
	if !st.VPNDetected {
		t.Errorf("expected VPNDetected=true when tun0/wg0/tailscale0 are UP")
	}
	if len(st.VPNInterfaces) < 3 {
		t.Errorf("expected detected VPN interfaces list, got %v", st.VPNInterfaces)
	}

	// Ensure 169.254.12.34, 127.0.0.1, down 192.168.1.99, and 100.64.0.12 are NOT in candidates.
	for _, c := range st.Candidates {
		if strings.HasPrefix(c.IP, "169.254.") || strings.HasPrefix(c.IP, "127.") || c.IP == "192.168.1.99" || c.IP == "100.64.0.12" {
			t.Errorf("unexpected candidate IP %q (%s)", c.IP, c.InterfaceName)
		}
	}
	// First two candidates should be the real LAN interfaces (Wi-Fi 192.168.1.50 then Ethernet 10.0.0.25).
	if len(st.Candidates) < 2 || st.Candidates[0].IP != "192.168.1.50" || st.Candidates[1].IP != "10.0.0.25" {
		t.Errorf("expected top candidates [192.168.1.50, 10.0.0.25], got %+v", st.Candidates)
	}
	if st.Candidates[0].Kind != "lan" || !st.Candidates[0].Recommended {
		t.Errorf("expected top candidate kind=lan recommended=true, got %+v", st.Candidates[0])
	}
}

func TestNetworkOfflineModeAndRecoveryOnRefresh(t *testing.T) {
	var mu sync.Mutex
	up := net.FlagUp | net.FlagBroadcast
	current := []launcher.NetInterface{
		makeIface("lo", net.FlagUp|net.FlagLoopback, "127.0.0.1"),
		makeIface("Wi-Fi", up, "169.254.9.9"),
		makeIface("vEthernet (WSL)", up, "172.25.0.1"),
	}

	nm := launcher.NewNetworkManager(8085, "", func() ([]launcher.NetInterface, error) {
		mu.Lock()
		defer mu.Unlock()
		return append([]launcher.NetInterface(nil), current...), nil
	})

	st := nm.Status()
	if !st.Offline {
		t.Fatalf("expected offline=true when only loopback, link-local, and WSL exist; got %+v", st)
	}
	if st.ActiveIP != "" {
		t.Errorf("expected empty ActiveIP when offline, got %q", st.ActiveIP)
	}
	if st.PlayURL != "http://localhost:8085/play" {
		t.Errorf("expected local fallback PlayURL when offline, got %q", st.PlayURL)
	}

	// Wi-Fi comes online with RFC 1918 address.
	mu.Lock()
	current = append(current, makeIface("Wi-Fi", up, "192.168.15.20"))
	mu.Unlock()

	st2, changed := nm.Refresh()
	if !changed {
		t.Errorf("expected changed=true after transitioning from offline to online")
	}
	if st2.Offline || st2.ActiveIP != "192.168.15.20" {
		t.Fatalf("expected automatic recovery to 192.168.15.20, got %+v", st2)
	}
	if st2.PlayURL != "http://192.168.15.20:8085/play" {
		t.Errorf("expected updated LAN PlayURL, got %q", st2.PlayURL)
	}
}

func TestNetworkManualSelectionAndLostIPDetection(t *testing.T) {
	var mu sync.Mutex
	up := net.FlagUp | net.FlagBroadcast
	current := []launcher.NetInterface{
		makeIface("Wi-Fi", up, "192.168.1.50"),
		makeIface("Ethernet", up, "10.0.0.15"),
	}

	nm := launcher.NewNetworkManager(8080, "", func() ([]launcher.NetInterface, error) {
		mu.Lock()
		defer mu.Unlock()
		return append([]launcher.NetInterface(nil), current...), nil
	})

	// Host manually picks Ethernet 10.0.0.15.
	st, err := nm.SelectIP("10.0.0.15")
	if err != nil {
		t.Fatalf("SelectIP failed: %v", err)
	}
	if !st.ManualOverride || st.ActiveIP != "10.0.0.15" || st.PlayURL != "http://10.0.0.15:8080/play" {
		t.Fatalf("expected manual override to 10.0.0.15, got %+v", st)
	}

	// Ethernet cable unplugged -> 10.0.0.15 disappears.
	mu.Lock()
	current = []launcher.NetInterface{
		makeIface("Wi-Fi", up, "192.168.1.50"),
	}
	mu.Unlock()

	stLost, _ := nm.Refresh()
	if !stLost.IPLost || stLost.IPLostWarning == "" {
		t.Fatalf("expected IPLost=true with PT-BR warning when manually selected IP vanishes, got %+v", stLost)
	}

	// Returning to automatic mode clears manual override and picks Wi-Fi 192.168.1.50.
	stAuto, err := nm.SelectIP("")
	if err != nil {
		t.Fatalf("SelectIP('') auto failed: %v", err)
	}
	if stAuto.ManualOverride || stAuto.IPLost || stAuto.ActiveIP != "192.168.1.50" {
		t.Fatalf("expected return to auto 192.168.1.50 without IPLost, got %+v", stAuto)
	}

	// Invalid IP rejected cleanly.
	if _, err := nm.SelectIP("not-an-ip"); err == nil {
		t.Errorf("expected error for invalid IP in SelectIP")
	}
}
