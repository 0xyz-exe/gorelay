package outbound

import "net"

// PublicIP rejects special-use destinations, including IPv4-mapped IPv6.
func PublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
		if ip[0] == 100 && ip[1]&0xc0 == 64 {
			return false
		}
		if ip[0] == 169 && ip[1] == 254 {
			return false
		}
		if ip[0] == 192 && ip[1] == 0 && ip[2] == 0 {
			return false
		}
		if ip[0] == 198 && (ip[1] == 18 || ip[1] == 19) {
			return false
		}
		if ip[0] == 192 && ip[1] == 88 && ip[2] == 99 {
			return false
		}
		if ip[0] == 255 {
			return false
		}
		if (ip[0] == 192 && ip[1] == 0 && ip[2] == 2) || (ip[0] == 198 && ip[1] == 51 && ip[2] == 100) || (ip[0] == 203 && ip[1] == 0 && ip[2] == 113) {
			return false
		}
	} else if len(ip) == net.IPv6len {
		if ip[0]&0xe0 != 0x20 {
			return false
		}
		if ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x0d && ip[3] == 0xb8 {
			return false
		}
	}
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified() && !ip.IsMulticast()
}
