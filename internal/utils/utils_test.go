// Copyright (c) 2025 @AmarnathCJD

package utils

import "testing"

// Each DC must resolve to its own IPv6 address when IPv6 is preferred. This
// guards against the bug where DC4's IPv6 entry pointed at DC2's address,
// making the client dial DC2 while claiming DC4 and Telegram reject the
// handshake with transport error -444 (invalid DC).
func TestDCListIPv6Addresses(t *testing.T) {
	want := map[int]string{
		1: "[2001:0b28:f23d:f001::a]:443",
		2: "[2001:067c:04e8:f002::a]:443",
		3: "[2001:0b28:f23d:f003::a]:443",
		4: "[2001:067c:04e8:f004::a]:443",
		5: "[2001:0b28:f23f:f005::a]:443",
	}
	for dc, expected := range want {
		if got := DCList.GetHostIP(dc, false, true); got != expected {
			t.Fatalf("DC%d IPv6 = %q, want %q", dc, got, expected)
		}
	}
}

func TestDCListIPv4Addresses(t *testing.T) {
	want := map[int]string{
		1: "149.154.175.58:443",
		2: "149.154.167.50:443",
		3: "149.154.175.100:443",
		4: "149.154.167.91:443",
		5: "91.108.56.151:443",
	}
	for dc, expected := range want {
		if got := DCList.GetHostIP(dc, false, false); got != expected {
			t.Fatalf("DC%d IPv4 = %q, want %q", dc, got, expected)
		}
	}
}

func TestSearchAddrIPv6(t *testing.T) {
	cases := map[int]string{
		1: "[2001:0b28:f23d:f001::a]:443",
		2: "[2001:067c:04e8:f002::a]:443",
		3: "[2001:0b28:f23d:f003::a]:443",
		4: "[2001:067c:04e8:f004::a]:443",
		5: "[2001:0b28:f23f:f005::a]:443",
	}
	for want, addr := range cases {
		if got := DCList.SearchAddr(addr); got != want {
			t.Fatalf("SearchAddr(%q) = %d, want %d", addr, got, want)
		}
	}
}
