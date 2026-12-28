package main

import (
	"math"
	"net/http"
	"strconv"
	"strings"
)

// meshScanProblem says why a pre-check heard nothing, or "" when the scans ran.
func meshScanProblem(out string) string {
	if len(parseMeshScan(out)) > 0 {
		return ""
	}
	problem := ""
	for _, line := range splitInventorySections(out)["scan"] {
		switch f := strings.Fields(line); {
		case len(f) == 2 && f[0] == "failed":
			return "the scan did not run, so nearby access points are unknown"
		case len(f) == 2 && f[0] == "busy":
			problem = "devices are connected, so it was not scanned; try again when nobody is on it"
		}
	}
	return problem
}

// OB6 Wi-Fi link pre-check and preview (docs/one-button-setup.md 8.3), dark behind
// wifiLinkUnlocked. The pre-check is a read-only scan from each access point's final place;
// the result is ingested as neighbour-AP evidence so the plan uses the store. The preview
// is the plan without an apply and without a key.

var meshScanOperation = operation{
	Name: "mesh_scan", Label: "Wi-Fi link pre-check", Class: operationRead, Roles: rolesAdmin,
	Timeout: healthCheckTimeout, OutputLimit: 32 * 1024, Audit: auditBestEffort,
	command: `echo @@scan
for i in $(iw dev | awk '$1=="Interface"{print $2}'); do
w=$(iw dev "$i" info 2>/dev/null | awk '$1=="wiphy"{print $2}')
` + radioBusyShell + `
if [ "$busy" = 1 ]; then echo "busy $i"; elif o=$(iw dev "$i" scan ap-force 2>/dev/null); then
  echo "$o" | awk -v iface="$i" '/^BSS/{bss=$2} /signal:/{sig=$2} /SSID:/{ssid=$0; sub(/^[ \t]*SSID: /,"",ssid); if (bss!="") print "ap", iface, bss, sig, ssid}'
else echo "failed $i"; fi
done
true`,
}

type meshScanAP struct {
	Interface string
	BSSID     string
	SignalDBm int
	SSID      string
}

func parseMeshScan(out string) []meshScanAP {
	var aps []meshScanAP
	for _, line := range splitInventorySections(out)["scan"] {
		f := strings.Fields(line)
		if len(f) < 4 || f[0] != "ap" {
			continue
		}
		// Real iw prints two decimals ("-8.00"); Atoi dropped every AP.
		sigF, err := strconv.ParseFloat(f[3], 64)
		if err != nil || math.IsNaN(sigF) || math.IsInf(sigF, 0) {
			continue
		}
		sig := int(math.Round(sigF))
		ssid := ""
		if len(f) > 4 {
			ssid = cleanInventoryField(strings.Join(f[4:], " "))
		}
		aps = append(aps, meshScanAP{Interface: cleanInventoryField(f[1]), BSSID: cleanInventoryField(f[2]), SignalDBm: sig, SSID: ssid})
	}
	return aps
}

type meshPrecheckRequest struct {
	DeviceIDs []string `json:"device_ids"`
}

func (a *app) precheckNetworkMesh(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "precheck_network_mesh") {
		return
	}
	var in meshPrecheckRequest
	if err := decodeJSONBody(w, r, 8*1024, &in); err != nil || len(in.DeviceIDs) == 0 {
		writeError(w, http.StatusBadRequest, "pick at least one access point to scan")
		return
	}
	for _, raw := range in.DeviceIDs {
		id := strings.ToLower(strings.TrimSpace(raw))
		if !validUUID(id) {
			writeError(w, http.StatusBadRequest, "invalid device ID")
			return
		}
		target, err := a.loadDeviceTarget(r.Context(), id)
		if err != nil {
			status, msg := targetError(err)
			writeError(w, status, msg)
			return
		}
		session, err := openDeviceSession(r.Context(), target, healthCheckTimeout)
		if err != nil {
			writeError(w, http.StatusBadGateway, "could not open a verified SSH session to "+target.Name)
			return
		}
		res := session.run(meshScanOperation)
		session.Close()
		if res.Status != "ok" {
			writeError(w, http.StatusBadGateway, "the scan failed on "+target.Name+": "+res.Error)
			return
		}
		if problem := meshScanProblem(res.Output); problem != "" {
			writeError(w, http.StatusConflict, target.Name+": "+problem)
			return
		}
		// Keep only the strongest AP per interface. The mesh signal check reads the weakest
		// stored neighbour, so an unrelated weak AP must not drag it down.
		best := map[string]meshScanAP{}
		for _, ap := range parseMeshScan(res.Output) {
			if cur, ok := best[ap.Interface]; !ok || ap.SignalDBm > cur.SignalDBm {
				best[ap.Interface] = ap
			}
		}
		for _, ap := range best {
			a.ingestFactRecord(r.Context(), ingestSourceRefresh, id, deviceRecord{
				Category: "wifi", Entity: entityNeighbourAP, Key: ap.Interface + "/" + ap.BSSID,
				Fields: map[string]string{"signal": strconv.Itoa(ap.SignalDBm), "ssid": ap.SSID},
			}, false)
		}
	}
	view, err := a.buildMeshView(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read stored mesh readiness")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type meshPreview struct {
	Band            string         `json:"band"`
	Channel         string         `json:"channel"`
	MeshID          string         `json:"mesh_id"`
	Nodes           []meshNodeView `json:"nodes"`
	Blockers        []string       `json:"blockers"`
	Warnings        []string       `json:"warnings"`
	RollbackSeconds int            `json:"rollback_seconds"`
	UnplugRequired  bool           `json:"unplug_required"`
	Notes           []string       `json:"notes"`
}

func (a *app) previewNetworkMesh(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_network_mesh") {
		return
	}
	var req meshApplyRequest
	if err := decodeJSONBody(w, r, 16*1024, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid mesh preview request")
		return
	}
	nodes, err := a.meshNodes(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read stored mesh packages")
		return
	}
	seen := map[string]bool{}
	var nodeSet []nodePackages
	for _, raw := range req.DeviceIDs {
		id := strings.ToLower(strings.TrimSpace(raw))
		if !validUUID(id) {
			writeError(w, http.StatusBadRequest, "invalid device ID")
			return
		}
		seen[id] = true
	}
	for _, n := range nodes {
		if seen[n.DeviceID] {
			nodeSet = append(nodeSet, n)
		}
	}
	wpad := meshWpadCheck(nodeSet)
	a.fillWpadClients(r.Context(), &wpad)
	cfgs := map[string]uciConfig{}
	var minSignal *int
	for _, n := range nodeSet {
		if sc, ok, err := a.stateConfigOf(r.Context(), n.DeviceID); err == nil && ok {
			cfgs[n.DeviceID] = sc.Cfg
		}
		var sig int
		if err := a.db.QueryRow(r.Context(), `SELECT MIN((fields->>'signal')::int) FROM device_records WHERE device_id=$1 AND category='wifi' AND entity IN ($2,$3) AND (fields->>'signal') ~ '^-[0-9]+$'`, n.DeviceID, entityNeighbourAP, entityChanSurvey).Scan(&sig); err == nil && sig < 0 {
			if minSignal == nil || sig < *minSignal {
				s := sig
				minSignal = &s
			}
		}
	}
	band, ch, meshID, msg := validateMeshApply(req, wpad, cfgs, minSignal)
	out := meshPreview{Band: band, Channel: ch, MeshID: meshID, Nodes: []meshNodeView{}, Blockers: []string{}, Warnings: []string{},
		RollbackSeconds: meshRollbackSeconds, UnplugRequired: true,
		Notes: []string{"The mesh key is generated at apply and never shown.", "Keep the cable plugged in until the app says the link is stable."}}
	if msg != "" {
		out.Blockers = append(out.Blockers, msg)
	}
	view, err := a.buildMeshView(r.Context())
	if err == nil {
		out.Nodes = view.Nodes
		out.Warnings = append(out.Warnings, view.Warnings...)
	}
	writeJSON(w, http.StatusOK, out)
}
