# OpenManage documentation

This is the index for the documents in `docs/`. The [README](../README.md) is the short landing page. The roadmap is [plan.md](../plan.md).

## Getting started

For operators who install OpenManage and add devices.

- [Home setup](home-setup.md): install on a Proxmox LXC with Docker, add OpenWrt routers and access points, and enable optional RADIUS.
- [Backup and recovery](backup-recovery.md): back up the database and the encryption key, restore them, and run the restore drill. Read it before you enroll devices.

## Using OpenManage

For administrators who run the web interface, and for anyone who calls the API.

- [HTTP API](api.md): every route, its role rules and its error codes.
- [Wi-Fi sign-in setup](radius-client-setup.md): turn on built-in RADIUS, switch an access point to it, and test with a phone.
- [Addresses (read-only IPAM)](ipam.md): subnets, the address list, conflict checks, fixed-IP detection and the free-address hint.
- [Guest Wi-Fi QR](guest-wifi-qr.md): the guest-network rule, who can show a code, and what is audited.
- [VLANs (pillar 8)](vlan-design.md): topology discovery, presets, per-switch instructions, the tagged-path test, and apply with rollback. OpenManage never configures switches.
- [Wi-Fi floor plan and clients](device-location-map.md): the floor plan, client dots, roaming history and privacy notes.
- [Shared settings and fleet preview](shared-settings-design.md): design for fleet settings (pillar 7, draft).
- [Central settings build design](settings-design.md): S4 passphrase writes, whole-device settings page, fleet round two, new device from template (pillar 7, draft).
- [Bandwidth and flow tracking](bandwidth-design.md): design for the Usage page (pillar 6, draft).
- [Wi-Fi roaming profile](roaming-profile.md): what the one-click roaming profile sets, which access points qualify, undo and risks.
- [Auto channel by congestion](auto-channel-design.md): design for the optional hourly 5/6 GHz channel picker (draft).
- [Monitoring](mvp-monitoring-preview.md): how opt-in health monitoring runs, its limits and how to roll it back.
- [Firmware upgrades](firmware-upgrades.md): upgrade plans, pre-flash and device backups, package sources and staged rollout. It mixes design notes with the status of each phase.

## Security

For reviewers and administrators who decide whether OpenManage is safe to rely on.

- [Security audit](security-audit.md): safety findings, with their status (open, partly addressed or remediated).
- [Built-in RADIUS design](radius-design.md): the EAP method, identities, certificates and threat model for Wi-Fi sign-in.

## Development and CI

For contributors and maintainers.

- [Architecture](architecture.md): runtime shape, code layout, device-operation model and security invariants.
- [CI runners](ci-runners.md): the self-hosted runner, its restricted network helper for the QEMU test, and the rules for which workflows may use it.
- [AGENTS.md](../AGENTS.md): workflow, project constraints and the rules for coding agents and contributors.
- [CODEQUALITY.md](../CODEQUALITY.md): the code quality standard.
- [plan.md](../plan.md): the roadmap, the current priority and the status of each section.
- [UI v2 design system](ui-v2/design-system.md): tokens, components, page plan and build slices for the light redesign, with HTML mocks.
