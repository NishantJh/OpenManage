package main

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Guest Wi-Fi wizard, slice S6a (docs/guided-care.md, D6): a read-only readiness check and
// ordered step list for a guest VLAN. VLAN only: when the home cannot take a guest VLAN the
// wizard refuses and points at the share flow (S6c). Nothing is written to a device and
// nothing is stored; apply and undo are built after the lab proves the VLAN applies.

type guestWizardRequest struct {
	SSID    string   `json:"ssid,omitempty"`
	VLANID  *int     `json:"vlan_id,omitempty"`
	Subnet  string   `json:"subnet,omitempty"`
	Name    string   `json:"name,omitempty"`
	Include []string `json:"include_aps,omitempty"`
}

type guestWizardStep struct {
	Kind       string `json:"kind"` // router, path_test, ap, switch, ssid
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	Text       string `json:"text"`
	NeedsTest  bool   `json:"needs_path_test,omitempty"`
}

type guestWizardSkip struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Reason     string `json:"reason"`
}

type guestWizardPlan struct {
	ReadOnly      bool              `json:"read_only"`
	Ready         bool              `json:"ready"`
	Refusal       string            `json:"refusal,omitempty"`
	Conflict      string            `json:"conflict,omitempty"`       // existing router config the name would overwrite
	SuggestedName string            `json:"suggested_name,omitempty"` // free name to send back as name
	Alternative   string            `json:"alternative,omitempty"`    // "share" when refused
	VLANID        int               `json:"vlan_id,omitempty"`
	Name          string            `json:"name,omitempty"`
	Subnet        string            `json:"subnet,omitempty"`
	Findings      []vlanPlanFinding `json:"findings"`
	Steps         []guestWizardStep `json:"steps"`
	Skipped       []guestWizardSkip `json:"skipped"`
	CheckedAt     time.Time         `json:"checked_at"`
}

const guestWizardShareHint = "Use Share guest Wi-Fi to hand out codes for a guest network you already have."

// guestNameConflict reports when the guest network name (default "guest") is already used by
// any interface, network section or DHCP section on the router, and a free name to offer.
// The wizard never reuses or rewrites existing router config.
func guestNameConflict(devices []vlanPlanInput, name string) (string, string) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "guest"
	}
	for i := range devices {
		if devices[i].Role != "router" {
			continue
		}
		cfg := devices[i].Cfg
		used := func(n string) bool {
			if sectionExists(cfg, "network", n) || sectionExists(cfg, "dhcp", n) {
				return true
			}
			for _, iface := range devices[i].Net.Networks {
				if iface.Name == n {
					return true
				}
			}
			return false
		}
		if !used(name) {
			return "", ""
		}
		suggest := name + "2"
		for j := 3; used(suggest) && j < 100; j++ {
			suggest = name + strconv.Itoa(j)
		}
		return fmt.Sprintf("The router already has a network named %q, and OpenManage will not overwrite it.", name), suggest
	}
	return "", ""
}

// buildGuestWizardPlan wraps the guest VLAN plan (V2) and adds the wizard's gates. It never
// changes the plan's firewall result: the guest preset is already Internet only.
func buildGuestWizardPlan(devices []vlanPlanInput, req guestWizardRequest, now time.Time) (guestWizardPlan, string) {
	out := guestWizardPlan{ReadOnly: true, CheckedAt: now, Findings: []vlanPlanFinding{}, Steps: []guestWizardStep{}, Skipped: []guestWizardSkip{}}
	if conflict, suggest := guestNameConflict(devices, req.Name); conflict != "" {
		out.Name, out.Conflict, out.SuggestedName = strings.TrimSpace(req.Name), conflict, suggest
		out.Refusal = conflict + " Nothing was changed. Pick another name, for example " + suggest + "."
		return out, ""
	}
	plan, msg := buildVLANPlan(devices, vlanPlanRequest{Preset: "guest", Name: req.Name, VLANID: req.VLANID, Subnet: req.Subnet}, now)
	if msg != "" {
		return out, msg
	}
	out.Findings, out.VLANID, out.Name, out.Subnet = plan.Findings, plan.VLANID, plan.Name, plan.Subnet
	refuse := func(text string) (guestWizardPlan, string) {
		out.Refusal, out.Alternative = text+" "+guestWizardShareHint, "share"
		return out, ""
	}
	var router *vlanPlanDevice
	for i := range plan.Devices {
		if plan.Devices[i].Role == "router" {
			router = &plan.Devices[i]
		}
	}
	// Per-AP link blockers skip that AP (wireless backhaul, unknown port); any other blocker refuses.
	skipReason := map[string]string{}
	var firstBlocker string
	for _, f := range plan.Findings {
		if f.Severity != "blocker" {
			continue
		}
		if (f.Code == "wireless_backhaul" || f.Code == "ap_path_unknown") && f.DeviceID != "" {
			skipReason[f.DeviceID] = f.Text
			continue
		}
		if firstBlocker == "" {
			firstBlocker = f.Text
		}
	}
	if firstBlocker != "" || router == nil || router.Status == "blocked" {
		if firstBlocker == "" && router != nil {
			firstBlocker = router.Reason
		}
		if firstBlocker == "" {
			return refuse("Your router cannot take a guest network yet.")
		}
		return refuse("Your router cannot take a guest network yet: " + firstBlocker)
	}
	for id, reason := range skipReason {
		name := id
		for i := range devices {
			if devices[i].ID == id {
				name = devices[i].Name
			}
		}
		out.Skipped = append(out.Skipped, guestWizardSkip{id, name, reason})
	}
	sort.Slice(out.Skipped, func(i, j int) bool { return out.Skipped[i].DeviceName < out.Skipped[j].DeviceName })
	if router.Status == "unchanged" {
		return refuse("The router already has this guest network.")
	}
	include := map[string]bool{}
	for _, id := range req.Include {
		include[id] = true
	}
	switchFor := map[string]bool{}
	for _, s := range plan.Switches {
		switchFor[s.DeviceID] = true
	}
	out.Steps = append(out.Steps, guestWizardStep{Kind: "router", DeviceID: router.DeviceID, DeviceName: router.DeviceName,
		Text: "Add the guest network and its firewall on the router."})
	out.Steps = append(out.Steps, guestWizardStep{Kind: "path_test", Text: "Test that guest traffic reaches each access point. No Wi-Fi name is created before this passes."})
	for _, d := range plan.Devices {
		if d.Role != "access_point" {
			continue
		}
		if len(req.Include) > 0 && !include[d.DeviceID] {
			out.Skipped = append(out.Skipped, guestWizardSkip{d.DeviceID, d.DeviceName, "Left out by you."})
			continue
		}
		if d.Status == "blocked" {
			out.Skipped = append(out.Skipped, guestWizardSkip{d.DeviceID, d.DeviceName, d.Reason})
			continue
		}
		if switchFor[d.DeviceID] {
			out.Steps = append(out.Steps, guestWizardStep{Kind: "switch", DeviceID: d.DeviceID, DeviceName: d.DeviceName,
				Text: "Set the guest VLAN on the switch ports for " + d.DeviceName + " (steps shown).", NeedsTest: true})
		}
		out.Steps = append(out.Steps,
			guestWizardStep{Kind: "ap", DeviceID: d.DeviceID, DeviceName: d.DeviceName, Text: "Carry the guest network on " + d.DeviceName + ".", NeedsTest: true},
			guestWizardStep{Kind: "ssid", DeviceID: d.DeviceID, DeviceName: d.DeviceName, Text: "Add the guest Wi-Fi name on " + d.DeviceName + ". Existing names and passwords stay.", NeedsTest: true})
	}
	out.Ready = true
	return out, ""
}

// postGuestWizardPreview serves POST /api/guest-network/preview. Admin only, like the VLAN plan.
func (a *app) postGuestWizardPreview(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation}) {
		return
	}
	if !a.requireRouter(w, r, "preview_guest_wizard") {
		return
	}
	var in guestWizardRequest
	if err := decodeJSONBody(w, r, vlanPlanBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid guest network request")
		return
	}
	devices, status, msg := a.loadVLANPlanInputs(r.Context())
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), vlanPlanTimeout)
	defer cancel()
	devices = a.readVLANPlanDevices(ctx, devices)
	plan, msg := buildGuestWizardPlan(devices, in, time.Now().UTC())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}
