# Local network

Manage IP addresses, DHCP/DNS, VLANs, and VLAN path tests from one place (`/local-network`).

## Tabs

- **Addresses:** View active leases, neighbour entries, static reservations, address conflicts, and automatic rules.
- **DHCP and DNS:** Edit router address pools, local hostnames, and upstream DNS resolvers through review and Undo.
- **VLAN:** Plan VLANs across your router and access points before applying anything.
- **Path test (Expert):** Verify that a VLAN crosses cables and unmanaged switches before applying it.

## Redirects

- `/addresses` redirects to `/local-network` (preserving `?tab=`).
- `/network/plan` redirects to `/local-network?tab=segments`.
- `/network/path-test` and old `/health?tab=path-test` links redirect to `/local-network?tab=path-test`.
