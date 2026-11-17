import { afterEach, describe, expect, it } from "vitest";
import { can, setActions } from "../permissions";

type R = "admin" | "operator" | "readonly";
const roles: R[] = ["admin", "operator", "readonly"];

// Copies of the server sets (cmd/openmanage/permissions.go: rolesAdmin, rolesOperate, rolesAll).
const rolesAdmin = ["admin"];
const rolesOperate = ["admin", "operator"];
const rolesAll = ["admin", "operator", "readonly"];

// One row per check converted in the IPAM screens: the action the server table gives the
// endpoint the control calls, its real role list, and the old role expression it replaces.
const cases: { action: string; allowed: string[]; old: (role: R) => boolean; where: string }[] = [
  {
    action: "put_i_p_a_m_note",
    allowed: rolesAdmin,
    old: (r) => r === "admin",
    where: "Add note / Edit note",
  },
  {
    action: "put_plan_tag",
    allowed: rolesAdmin,
    old: (r) => r === "admin",
    where: "tag a device in a row menu / role select",
  },
  {
    action: "put_plan_role",
    allowed: rolesAdmin,
    old: (r) => r === "admin",
    where: "Address plan tab and Save role",
  },
  {
    action: "delete_plan_role",
    allowed: rolesAdmin,
    old: (r) => r === "admin",
    where: "Remove role",
  },
  {
    action: "put_auto_rule",
    allowed: rolesAdmin,
    old: (r) => r === "admin",
    where: "Automatic tab and the conflict rule switch",
  },
  {
    action: "undo_auto_change",
    allowed: rolesAdmin,
    old: (r) => r === "admin",
    where: "Undo an automatic change",
  },
  {
    action: "rearm_auto_change",
    allowed: rolesAdmin,
    old: (r) => r === "admin",
    where: "Re-enable an address",
  },
  {
    action: "put_stale_rule",
    allowed: rolesAdmin,
    old: (r) => r === "admin",
    where: "stale-device removal switch",
  },
  {
    action: "get_d_h_c_p_check",
    allowed: rolesAdmin,
    old: (r) => r === "admin",
    where: "Check my DHCP card",
  },
  {
    action: "list_auto_i_p_a_m",
    allowed: rolesOperate,
    old: (r) => r === "admin" || r === "operator",
    where: "Automatic section (read)",
  },
  {
    action: "list_stale_rules",
    allowed: rolesOperate,
    old: (r) => r === "admin" || r === "operator",
    where: "stale-device section (read)",
  },
];

afterEach(() => setActions([]));

describe("IPAM screen permissions", () => {
  for (const c of cases)
    it(c.action + " matches the old check for every role (" + c.where + ")", () => {
      for (const role of roles) {
        setActions(c.allowed.includes(role) ? [c.action] : []);
        expect(can(c.action), c.action + " as " + role).toBe(c.old(role));
      }
    });

  it("demo mode (all actions) shows every converted control", () => {
    setActions(["*"]);
    for (const c of cases) expect(can(c.action), c.action).toBe(true);
  });

  it("a viewer sees no admin or operator control", () => {
    setActions([]);
    for (const c of cases) expect(can(c.action), c.action).toBe(false);
  });

  it("rolesAll actions stay visible to every role", () => {
    for (const action of ["list_i_p_a_m", "get_i_p_a_m_plan", "ipam_free_address_handler"]) {
      for (const role of roles) {
        setActions(rolesAll.includes(role) ? [action] : []);
        expect(can(action), action + " as " + role).toBe(true);
      }
    }
  });
});
