package ratelimit

import "net/netip"

const (
	ipv6Prefix     = 64
	ipv6WidePrefix = 48
)

func NetKey(ip string) string {
	return keyAt(ip, ipv6Prefix)
}

func WideKey(ip string) string {
	return keyAt(ip, ipv6WidePrefix)
}

func keyAt(ip string, v6bits int) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.WithZone("").Unmap()
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, v6bits).Masked().String()
}
