-- One live VLAN apply at a time across both scopes. The original partial indexes keyed on
-- (status), which allowed one 'applying' and one 'undoing' row at the same time. A constant
-- expression makes the unique index cover every live row. Additive and restart-safe.
DROP INDEX IF EXISTS vlan_apply_runs_one_live;
CREATE UNIQUE INDEX IF NOT EXISTS vlan_apply_runs_one_live ON vlan_apply_runs ((true)) WHERE status IN ('applying', 'undoing');

DROP INDEX IF EXISTS vlan_ap_apply_runs_one_live;
CREATE UNIQUE INDEX IF NOT EXISTS vlan_ap_apply_runs_one_live ON vlan_ap_apply_runs ((true)) WHERE status IN ('applying', 'undoing');
