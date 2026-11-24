package main

import (
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/vlanplan"
)

// The VLAN plan types live in vlanplan so the planner is a pure package. These aliases keep
// the existing handlers, discovery code and tests unchanged; the wrappers below are the few
// helpers other main-package files call.
type (
	vlanPlanRequest      = vlanplan.Request
	vlanServiceTarget    = vlanplan.ServiceTarget
	vlanPlanFinding      = vlanplan.Finding
	vlanPlanDevice       = vlanplan.Device
	vlanPlan             = vlanplan.Plan
	vlanPlanInput        = vlanplan.Input
	vlanManualSwitchInfo = vlanplan.ManualSwitchInfo
)

var vlanPresets = vlanplan.Presets

// buildVLANPlan builds the V1 topology from the same reads, then hands the verdicts to the
// pure planner. The topology stays in the main package because it also serves the Map page.
func buildVLANPlan(devices []vlanPlanInput, req vlanPlanRequest, now time.Time) (vlanPlan, string) {
	v1 := make([]vlanDeviceInput, len(devices))
	for i := range devices {
		v1[i] = vlanDeviceInput{
			ID: devices[i].ID, Name: devices[i].Name, Address: devices[i].Address, Role: devices[i].Role,
			SwitchHint: devices[i].SwitchHint,
			Reachable:  devices[i].Reachable, Reason: devices[i].Reason, Obs: devices[i].Obs, Cfg: devices[i].Net,
		}
	}
	top := buildVLANTopology(v1, now)
	pkgTop := vlanplan.Topology{Warnings: top.Warnings}
	for _, d := range top.Devices {
		pkgTop.Devices = append(pkgTop.Devices, vlanplan.TopologyDevice{
			DeviceID: d.DeviceID, DeviceName: d.DeviceName, Status: d.Status, Reason: d.Reason,
		})
	}
	return vlanplan.Build(devices, req, now, pkgTop)
}

func parseFirewallConfig(cfg uciConfig) vlanplan.FirewallInfo {
	return vlanplan.ParseFirewallConfig(cfg)
}

func hasBlocker(findings []vlanPlanFinding) bool { return vlanplan.HasBlocker(findings) }

func deviceHasVLAN(netInfo networkConfigInfo, id int) bool {
	return vlanplan.DeviceHasVLAN(netInfo, id)
}

func planAPVLAN(ap *vlanPlanInput, name string, id int, ports map[string]bool, findings *[]vlanPlanFinding) vlanPlanDevice {
	return vlanplan.PlanAPVLAN(ap, name, id, ports, findings)
}

func bareBridgeInterfaces(cfg uciConfig, bridge string) []string {
	return vlanplan.BareBridgeInterfaces(cfg, bridge)
}

func findInterface(cfg uciConfig, name string) (string, bool) {
	return vlanplan.FindInterface(cfg, name)
}

func cloneUCI(cfg uciConfig) uciConfig { return vlanplan.CloneUCI(cfg) }

func sectionExists(cfg uciConfig, pkg, name string) bool {
	return vlanplan.SectionExists(cfg, pkg, name)
}

func freeSectionName(cfg uciConfig, pkg, base string) string {
	return vlanplan.FreeSectionName(cfg, pkg, base)
}

func addSection(cfg uciConfig, pkg, name, typ string, options map[string]string) {
	vlanplan.AddSection(cfg, pkg, name, typ, options)
}

func parseBridgeVLANPorts(value string) []vlanPortMode {
	return vlanplan.ParseBridgeVLANPorts(value)
}

func validVLANID(id int) bool { return vlanplan.ValidVLANID(id) }
