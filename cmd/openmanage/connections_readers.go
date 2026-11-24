package main

// Readers for the connections store (C7, docs/connections.md section 5). Every feature asks
// this file instead of inferring an uplink from a forwarding table, so one answer is used
// everywhere: the port a device reaches the LAN through, the path to the router, and the
// medium (cable or Wi-Fi backhaul). The store is the only source; these helpers add no SSH
// read and never write.

// deviceLink returns the stored uplink row of one device, if it has one.
func deviceLink(links []networkLink, deviceID string) *networkLink {
	for i := range links {
		if links[i].ChildKind == linkDevice && links[i].ChildID == deviceID {
			return &links[i]
		}
	}
	return nil
}

// deviceLinkPort is the port a device reaches the LAN through. An AP uses it to tell its
// own clients from the whole LAN seen on its uplink port.
func deviceLinkPort(links []networkLink, deviceID string) string {
	if l := deviceLink(links, deviceID); l != nil {
		return l.ChildPort
	}
	return ""
}
