package settingscatalog

// Lookup finds a field by key: the fixed pages first, then the per-device builders (Wi-Fi,
// network interfaces, firewall zones, DHCP) that name sections by what they hold.
func Lookup(key string) (Field, bool) {
	for _, page := range Pages {
		for _, f := range page.Fields {
			if f.Key == key {
				return f, true
			}
		}
	}
	if f, ok := WirelessFieldByKey(key); ok {
		return f, true
	}
	if f, ok := NetworkInterfaceFieldByKey(key); ok {
		return f, true
	}
	if f, ok := FirewallFieldByKey(key); ok {
		return f, true
	}
	if f, ok := SQMFieldByKey(key); ok {
		return f, true
	}
	return DHCPFieldByKey(key)
}
