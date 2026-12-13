package outbound

import (
	"net"
	"testing"
)

func TestPublicIPBlocksSpecialUseRanges(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "224.0.0.1", "0.0.0.0", "100.64.0.1", "198.18.0.1", "::1", "::ffff:127.0.0.1", "ff02::1"} {
		if PublicIP(net.ParseIP(raw)) {
			t.Errorf("accepted non-public address %s", raw)
		}
	}
	if !PublicIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("rejected public IPv4")
	}
}
