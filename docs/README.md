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
- [Addresses and DHCP (IPAM)](ipam.md): subnets, the address list, conflict checks, fixed-IP detection, the free-address hint, reservations, the DHCP pool suggestion, guided "Check my DHCP" cleanup and opt-in stale-reservation removal. The page is split into Overview, Addresses, Reservations, Address plan and Automatic tabs.
- [Guest Wi-Fi QR](guest-wifi-qr.md): the guest-network rule, who can show a code, and what is audited.
- [VLANs (pillar 8)](vlan-design.md): discovery, read-only plan, tagged-path test and router apply/undo; firewall rules per preset and OpenManage never configures switches.
- [Guided network care (pillar 11)](updateplan.md): the plan for the attention feed, combined Wi-Fi optimize with trial-and-keep, coverage advice, the guest wizard, client verdicts, symptom runbooks and simple mode.
- [VLAN tagging through managed switches](vlan-switch-setup.md): why the first live path test failed, safe step order for Access/Trunk switches with a check and recovery per step, and the lab that runs it.
- [VLAN firewall editor (spec)](vlan-firewall-editor.md): pick-and-choose uses, Ask before any block, locked router rows and an advanced rule view (after V4).
- [Wi-Fi floor plan and clients](device-location-map.md): the floor plan, client dots, roaming history, the Map / Edit rooms / Room calibration tabs, and privacy notes.
- [Shared settings and fleet preview](shared-settings-design.md): S1-S3 fleet settings, previews, drift Adopt/Revert and shared Wi-Fi keys are built; S4 per-device passphrase writes are built and covered in the central settings design.
- [Central settings build design](settings-design.md): S4 passphrase writes, W1-W4 whole-device settings (Interfaces, DHCP/DNS, Wireless, System, Firewall, raw UCI view), F1 fleet keys and the F4 scope view are built; F2-F3 and new-device templates are planned.
- [Bandwidth and flow tracking](bandwidth-design.md): B1a-B1c are built (interface counters, per-client Wi-Fi bytes, Usage page); B2 and B3 are planned.
- [Wi-Fi roaming profile](roaming-profile.md): what the one-click roaming profile sets, which access points qualify, undo and risks.
- [Auto channel by congestion](auto-channel-design.md): built; the optional hourly 5/6 GHz channel picker with a 60 second rollback. Real-device check pending.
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
