package network

import (
	"net"
	"strings"
)

// InterfaceIP represents an active, usable local IPv4 address.
type InterfaceIP struct {
	Name string
	IP   string
}

var ignoredPrefixes = []string{
	"docker",
	"br-",
	"veth",
	"virbr",
	"cni",
	"flannel",
	"kube",
	"tun",
	"tap",
	"wg",
	"tailscale",
	"zt",
}

// ActiveIPv4 returns all UP, non-loopback IPv4 interfaces, filtering out
// common virtual/container interfaces (docker0, br-*, veth*, virbr*, etc.).
func ActiveIPv4() ([]InterfaceIP, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}

	var results []InterfaceIP
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isVirtualInterface(iface.Name) {
			continue
		}

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		for _, addr := range addrs {
			ip := extractIPv4(addr)
			if ip == nil {
				continue
			}
			results = append(results, InterfaceIP{
				Name: iface.Name,
				IP:   ip.String(),
			})
		}
	}

	return results, nil
}

func isVirtualInterface(name string) bool {
	lower := strings.ToLower(name)
	for _, prefix := range ignoredPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func extractIPv4(addr net.Addr) net.IP {
	var ip net.IP
	switch v := addr.(type) {
	case *net.IPNet:
		ip = v.IP
	case *net.IPAddr:
		ip = v.IP
	}
	if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return nil
	}
	return ip.To4()
}
