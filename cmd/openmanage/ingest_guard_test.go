package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"sort"
	"strings"
	"testing"
)

// ingestReaderNotStored lists functions that read a device (session.run) and do not end in
// ingest or capture, with the reason (docs/device-data.md 9.2 rule 1).
var ingestReaderNotStored = map[string]string{
	"upstreamDNSServers":              "not stored: the router's upstream DNS servers, used to label one speed test run",
	"dnsInterceptCause":               "not stored: the router's port 53 rules, used to explain one DNS test",
	"steerDevice":                     "5 GHz steering: read, ask and forget; decisions go to wifi_steer_log, client facts are stored by the client poll",
	"readRadio":                       "Wi-Fi repair: who is connected, read before one restart and not kept; the verify step stores what is on the air",
	"readApplyWANProbe":               "audit W1/W4: gateway, public ping and name lookup compared before and after one apply or restore; judged once, the outcome is the change's or restore's status",
	"readRestoreHealth":               "audit W4: radios and dnsmasq the restored config expects, read once after a restore and judged at once; the outcome is the restore's status",
	"readCalibrationAP":               "room calibration: live read for one capture; only the captured device's signals are kept (wifi_room_samples), client facts are stored by the client poll",
	"sampleInternetHealth":            "time series in internet_health_samples (like usage_hourly), not device_records",
	"readIfaceBytes":                  "night tune path check: counters compared once inside one run, never stored",
	"ifaceRxBytes":                    "night tune path check: two counter reads compared once inside one run to prove the speed test crossed this device; a lone counter means nothing stored",
	"readDFSRules":                    "G4-lite: one-shot read of the regulatory database state, shown once in the radar-rules card; the Wi-Fi config it reads is stored (ingestLiveExport); the radar region itself is stored by the channel scan (wifi_channel_state)",
	"runDFSRulesApply":                "G4-lite: read-back after a regulatory.db install, judged once for the confirm-or-restore decision; the channel scan stores the region on its next read",
	"runDFSRulesUndo":                 "G4-lite: read-back after a regulatory.db restore, shown once; the channel scan stores the region on its next read",
	"guestHostapdCLIPresent":          "read-only hostapd_cli presence check before one guest key write",
	"readUsageFlows":                  "B3a live view: conntrack read shown once from a 10 s memory cache; docs/device-data.md says it stores nothing",
	"routerDNSNames":                  "not stored: AdGuard query log held in memory to name one live view; see routerQueryLogOperation",
	"readGeoBlockChain":               "not stored: read-back of the router's runtime country block chain before and after one apply; the active list is in geo_blocks",
	"applyGeoBlockRules":              "not stored: reads the runtime chain before and after one apply; the active list is in geo_blocks and the outcome is audited",
	"setRouterDevicePassword":         "OB3 dark: sets the root password and reads back only yes/no; the password is shown once, never stored",
	"firstContactRootPasswordHandler": "L8 dark: reads only yes/no whether root has a password, sets one when empty; shown once, never stored",
	"runIPAMSweep":                    "AO3 read-only /24 ping sweep behind apOnlyUnlocked: shown once to the admin, nothing stored",
	"portProbeDeps":                   "C3p device side: the probe stores its evidence (network_link_evidence, source=probe) in recordPortProbe after the send/read loop; this function only builds the session actions",
	"revalidateACDecisions":           "safety re-check right before a write; the apply that follows ingests",
	"exportDeviceConfigText":          "helper: returns the text; TestEveryFullConfigReadIsStored checks every caller stores it",
	"collectHealthNet":                "helper: runNetworkCheck stores the result through ingestNetHealth",
	"collectHealthDetail":             "helper: the health handler stores it through ingestHealthDetail",
	"restoreDeviceBackup":             "restore: the run ends in ingestConfigExportAs source restore",
	"restoreOnDevice":                 "restore helper: reads board and boot id around the write; result ingested by restoreDeviceBackup",
	"verifyAfterRestore":              "safety re-check after a write; restore ingests the final export",
	"readConfigCheck":                 "poll: its result goes through ingestOutsideChange and the poll's own ingest",
	"readDeviceNow":                   "refresh: refreshDeviceWith stores the read through ingestConfigExportAs and ingestFactsAs",
	"postFlashHealth":                 "post-flash check; the flash run stores a snapshot through captureSnapshotAs source flash",
	"guestPassTarget":                 "interface name for a guest write; the write path stores the new config afterwards",
	"monitorDevice":                   "poll: returns inventory and config check; its caller ingests both",
	"readNrsyncdNeighbors":            "helper: its caller stores the counts through ingestNeighSync",
	"runInternetDownChecks":           "triage text shown once (allowed kind)",
	"pollUsage":                       "Traffic bucket: counters written to usage_* in the same function",
	"pollDeviceUsage":                 "Traffic bucket: totals written to usage_* in the same function",
	"decideWifiOutcome":               "Wi-Fi package upgrade: manifests reach ingestManifest through the run hook h.Inventory",
	"pollWifiSwap":                    "Wi-Fi package upgrade: manifests reach ingestManifest through the run hook h.Inventory",
	"runWifiPackageUpgrade":           "Wi-Fi package upgrade: manifests reach ingestManifest through the run hook h.Inventory",
	"wifiPackagePreflight":            "Wi-Fi package upgrade: both callers store pf.Manifest (ingestManifest, h.Inventory)",
	"readApplyHealth":                 "safety re-check around one apply: running state before and after is compared and dropped; the apply stores its own read after confirm",
	"readDeviceLogs":                  "log text is never stored (L22): scrubbed and capped, shown once, and dropped",
	"runDeviceTool":                   "diagnostic output is shown once and dropped; the validated target is audited (L23)",
	"installConfirmedNrsyncdSource":   "read-only package manager and arch check before matching a confirmed nrsyncd package source; caller setupOneUsteerDevice ingests setup state",
}

func isIngestCall(name string) bool {
	return strings.HasPrefix(name, "ingest") || strings.HasPrefix(name, "capture") ||
		strings.HasPrefix(name, "store") || strings.HasPrefix(name, "persist")
}

// deviceReaders returns, per function, whether it calls <session>.run( and whether it reaches ingest.
func deviceReaders(t *testing.T) (readers map[string]bool, all map[string]bool) {
	readers, all = map[string]bool{}, map[string]bool{}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			all[fn.Name.Name] = true
			reads, stores := false, false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch fun := c.Fun.(type) {
				case *ast.SelectorExpr:
					if fun.Sel.Name == "run" {
						if id, ok := fun.X.(*ast.Ident); ok && (id.Name == "session" || id.Name == "verify" || id.Name == "sess" || id.Name == "s") {
							reads = true
						}
					}
					if isIngestCall(fun.Sel.Name) {
						stores = true
					}
				case *ast.Ident:
					if isIngestCall(fun.Name) {
						stores = true
					}
				}
				return true
			})
			if reads && !stores {
				readers[name+": "+fn.Name.Name] = true
			}
		}
	}
	return readers, all
}

func TestDeviceReadersEndInIngest(t *testing.T) {
	t.Parallel()
	readers, _ := deviceReaders(t)
	var names []string
	for k := range readers {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		fn := k[strings.Index(k, ": ")+2:]
		if _, ok := ingestReaderNotStored[fn]; ok {
			continue
		}
		t.Errorf("%s reads a device without ingest (docs/device-data.md 9.2); store the result or list the function in ingestReaderNotStored with a reason", k)
	}
}

func TestIngestReaderAllowListEntriesExist(t *testing.T) {
	t.Parallel()
	_, all := deviceReaders(t)
	for name := range ingestReaderNotStored {
		if !all[name] {
			t.Errorf("ingestReaderNotStored lists %s, which no longer exists", name)
		}
	}
}

// exportReadNotStoredHere lists functions that read the full configuration more often than
// they store it, with the true reason (store review R4). Everything else must store every full
// read it takes: a function with three export reads and one ingest call fails.
var exportReadNotStoredHere = map[string]unstoredRead{
	"exportDeviceConfigText":   {1, "helper: returns the text to its caller, which is counted as a read itself"},
	"readInsideRollbackWindow": {1, "read between apply and confirm: the device may still roll back (design section 4); the apply stores its own read after confirm (captureSnapshot)"},
	"applyVLANOpsWithCheck":    {1, "Verify read between apply and confirm (design section 4); the run stores its own read after confirm (captureSnapshot)"},
	"runWifiSecretChange":      {1, "Verify read between apply and confirm (design section 4); the run stores its own read after confirm (captureSnapshot)"},
	"readConfigCheck":          {1, "poll: returns the export in configCheck; ingestOutsideChange stores it (ingestConfigRead)"},
	"readDeviceNow":            {1, "refresh: returns the text in refreshRead; refreshDeviceWith stores it (ingestConfigRead)"},
}

// unstoredRead is how many full reads a function may take without storing them itself, and why.
type unstoredRead struct {
	n      int
	reason string
}

// exportOps are the operations that return the full configuration.
var exportOps = map[string]bool{"settingsExportOperation": true, "configExportOperation": true}

// configStoreCalls are the calls that put a full configuration text into the store.
var configStoreCalls = map[string]bool{"ingestLiveExport": true, "ingestConfigRead": true, "ingestConfigExportAs": true}

// sessionReadMethods are the deviceSession methods that can carry a read.
var sessionReadMethods = map[string]bool{"run": true, "runReadInput": true, "runBinary": true, "runWrite": true}

func mentionsExportOp(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && exportOps[id.Name] {
			found = true
		}
		return !found
	})
	return found
}

// exportReadCounts returns, per function, how many full-configuration reads it takes and how
// many times it stores one. Any receiver counts, and so does a call to the export helper.
func exportReadCounts(t *testing.T) map[string][2]int {
	out := map[string][2]int{}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			reads, stores := 0, 0
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				callee := ""
				switch fun := c.Fun.(type) {
				case *ast.SelectorExpr:
					callee = fun.Sel.Name
					if sessionReadMethods[callee] && len(c.Args) > 0 && mentionsExportOp(c.Args[0]) {
						reads++
					}
				case *ast.Ident:
					callee = fun.Name
				}
				if callee == "exportDeviceConfigText" {
					reads++
				}
				if configStoreCalls[callee] {
					stores++
				}
				return true
			})
			if reads > 0 {
				out[fn.Name.Name] = [2]int{reads, stores}
			}
		}
	}
	return out
}

func TestEveryFullConfigReadIsStored(t *testing.T) {
	t.Parallel()
	counts := exportReadCounts(t)
	var names []string
	for k := range counts {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, fn := range names {
		reads, stores := counts[fn][0], counts[fn][1]
		allowed := exportReadNotStoredHere[fn]
		switch unstored := reads - stores; {
		case unstored > allowed.n:
			t.Errorf("%s reads the full configuration %d time(s) and stores it %d time(s); %d unstored read(s) allowed (docs/device-data.md 9.2 rule 1). Store every read through ingestLiveExport, or list the function in exportReadNotStoredHere with the true reason", fn, reads, stores, allowed.n)
		case unstored < allowed.n:
			t.Errorf("%s is allowed %d unstored read(s) in exportReadNotStoredHere but has %d; lower or remove the entry", fn, allowed.n, max(unstored, 0))
		}
	}
	for fn := range exportReadNotStoredHere {
		if _, ok := counts[fn]; !ok {
			t.Errorf("exportReadNotStoredHere lists %s, which takes no full-configuration read", fn)
		}
	}
}

// readOperationBucket says, for every named read operation sent to a device, which store
// bucket its answer lands in, or why it is not stored (store review R4). A new read operation
// fails TestEveryReadOperationHasABucket until it is listed here, so "where does this fact
// go?" is answered when the read is written. Writes (opUCISet, opUCIApply, ...) are not reads.
var readOperationBucket = map[string]string{
	"pathTestOperation":           "not stored: a path test run the user asked for; the target is audited (docs/dev/design/diagnostics.md)",
	"mtuProbeOperation":           "not stored: a packet size test the user asked for; the target is audited (docs/dev/design/diagnostics.md)",
	"opReadAuthorizedKeys":        "system / ssh key and system / device access (storeDeviceAccess in readDeviceAccess)",
	"dfsRulesReadOperation":       "not stored: one-shot regulatory.db state for the radar-rules card (G4-lite); the region is stored by the channel scan",
	"dfsRulesFetchOperation":      "not stored: binary copy of regulatory.db, parsed once to build the one-byte fix",
	"settingsExportOperation":     "config: full export, ingestLiveExport (checked per read by TestEveryFullConfigReadIsStored)",
	"configExportOperation":       "config: full export, ingestConfigRead (checked per read by TestEveryFullConfigReadIsStored)",
	"configStampOperation":        "devices.config_stamp: digests of /etc/config files; a changed stamp triggers a full export",
	"healthOperations":            "device / device (ingestFactsAs); uptime, memory and storage lines are shown once (review R14: not stored yet)",
	"bridgeMACOperation":          "device_facts.mac (ingestFactsAs); the device's own LAN address",
	"readOperation:system_board":  "device / device: backup and restore compare the board; stored with the backup row",
	"backupHardwareOperation":     "device_backups.hardware_id: stored with the backup, compared at restore",
	"backupOperation":             "device_backups: the encrypted archive",
	"opBootID":                    "not stored: boot id compared before and after a reboot inside one job",
	"firmwareInventoryOperation":  "device / device, device / package (ingestInventoryOutput, ingestManifest) and firmware_inventories",
	"refreshPackagesOperation":    "device / package (ingestPackageFacts)",
	"boardFactsOperation":         "device / board, device / led (ingestBoardFacts, via ingestFactsAs)",
	"offloadDetectOperation":      "system / offload (ingestOffloadFacts, via ingestFactsAs)",
	"netStateOperation":           "device / network health (ingestNetHealth)",
	"netPingOperation":            "device / network health (ingestNetHealth)",
	"netDNSOperation":             "device / network health (ingestNetHealth)",
	"routerUpstreamDNSOperation":  "not stored: the router's upstream DNS servers, used to label one speed test",
	"routerDNSRedirectOperation":  "not stored: the router's port 53 rules, used to explain one DNS test",
	"internetHealthOperation":     "internet_health_samples (time series, Traffic-style; pruned after 7 days)",
	"healthDetailOperation":       "device / health detail, device / resources (ingestHealthDetail)",
	"maintenanceServiceOperation": "device / services (ingestServices)",
	"wifiClientsOperation":        "wifi_client_state and addresses / lease, addresses / neighbour (applyClientPoll, ingestObservationsAs)",
	"usageOperation":              "usage_* tables (Traffic bucket)",
	"nlbwOperation":               "usage_* tables (Traffic bucket)",
	"applyHealthOperation":        "not stored: dnsmasq, radio running state, hostapd BSS state and live channel compared before and after one apply (safety re-check); outcome is the change's status and detail",
	"applyWANProbeOperation":      "not stored: gateway ping, public ping and one name lookup compared before and after one apply or restore (safety re-check); outcome is the change's status and detail",
	"restoreExpectOperation":      "not stored: which radios and dnsmasq the restored config expects up, read once after a restore (safety re-check); outcome is the restore's status and detail",
	"acInfoOperation":             "wifi / radio state, neighbour AP, channel survey (ingestChannelScan) and wifi_channel_state",
	"radarLogOperation":           "wifi / radar event, wifi / DFS channel (ingestRadar)",
	"meshProbeOperation":          "wifi / mesh uplink (ingestMeshUplink)",
	"meshPeerProbeOperation":      "wifi / mesh uplink (ingestMeshUplink)",
	"meshBridgeHealthOperation":   "not stored: LAN bridge port state checked while STP rebuilds before the mesh apply; the outcome is the STP step's status and detail",
	"nrsyncdStatusOperation":      "wifi / neighbour sync (ingestNeighSync)",
	"nrsyncdVerifyOperation":      "wifi / neighbour sync (ingestNeighSync)",
	"nrsyncdNeighborsOperation":   "wifi / neighbour sync (ingestNeighSync)",
	"vlanObservationOperation":    "network / port, forwarding, arp, live route, port summary (ingestPortObservation)",
	"statusRoutesOperation":       "network / route (ingestStatusSnapshot)",
	"statusConnectionsOperation":  "network / connection count (ingestStatusSnapshot)",
	"statusCountersOperation":     "network / firewall counter (ingestStatusSnapshot)",
	"statusProcessesOperation":    "device / process summary (ingestStatusSnapshot)",
	"statusServicesOperation":     "device / service (ingestStatusSnapshot)",
	"statusWireGuardOperation":    "network / wireguard tool, tunnel, peer status (ingestStatusSnapshot)",
	"mwan3StatusOperation":        "network / wan link (ingestMwan3Status, volatile)",
	"tasksReadOperation":          "device / cron job, cron service, startup script, task script (ingestTasks; job commands masked)",
	"tasksCheckOperation":         "not stored: one executable check right before a task is written",
	"serviceActionOperation":      "not stored: one init script action; the read-back after it stores device / service; the action is audited (L19)",
	"statusSystemLogOperation":    "not stored: log text is never stored (L22); scrubbed and capped for one response",
	"statusKernelLogOperation":    "not stored: log text is never stored (L22); scrubbed and capped for one response",
	"locateStartOperation":        "not stored: sysfs LED trigger write for 30 s; the action and target are audited (L23)",
	"stopLocateOperation":         "not stored: sysfs LED trigger restore; the action is audited (L23)",
	"ledApplyOperation":           "not stored: sysfs LED write at run time; the light settings and each change are audited (status light)",
	"ledRestoreOperation":         "not stored: sysfs LED restore; the settings change is audited (status light)",
	"ledReloadOperation":          "not stored: re-runs the device's own led script; the settings change is audited (status light)",
	"kickClientOperation":         "not stored: hostapd deauth of one client; the action and masked client are audited",
	"bandSteerOperation":          "not stored: one BSS transition request; the answer is kept in wifi_steer_log and audited",
	"bandSteerReadOperation":      "wifi_steer_log / steering decisions only; client facts are stored by the client poll",
	"wolWakeOperation":            "not stored: typed etherwake magic packet on the LAN router; the action and masked MAC are audited",
	"wolInstallOperation":         "not stored: extra package install of etherwake; followed immediately by refreshPackagesOperation -> ingestPackageFacts",
	"vlanPathPingOperation":       "vlan_path_tests: the test result row",
	"vlanPathEvidenceOperation":   "vlan_path_tests: the test result row",
	"opGuestIfaceMap":             "not stored: interface names for one guest write; the write path stores the new config",
	"opGuestHostapdCli":           "not stored: hostapd_cli present check before one guest write",
	"opGuestHostapdUtilsInstall":  "device / package (refreshPackagesOperation + ingestPackageFacts after hostapd-utils install)",
	"opTriageRouteDump":           "not stored: triage text shown once (allowed kind)",
	"opTriagePing":                "not stored: triage text shown once (allowed kind)",
	"meshScanOperation":           "OB6 dark: strongest neighbour AP per interface goes to the neighbour AP entity (wifi)",
	"opRootPasswordState":         "not stored: OB3 check that the device password is set, shown once",
	"ledProbeOperation":           "device / light state (ingestLightState)",
	"sqmIfaceBytesOperation":      "live WAN device stored (network / wan live); rx counters read twice inside one night-tune probe and compared once (path check)",
	"routerSpeedOperation":        "probe / sqm speedtest: latest + history records (storeSpeedLatest, storeSpeedHistory) written by the callers",
	"sqmProbeOperation":           "OB4 dark: CPU to system/cpu and tc counters to probe/stats",
	"opAPSpeedCheck":              "probe / ap_speed_tool: installed flag and version (storeAPSpeedTool)",
	"connectionTableOperation":    "not stored: live connections shown once from a 10 s memory cache (B3a, allowed kind)",
	"routerQueryLogOperation":     "not stored: AdGuard query log used once to name destinations; only the top site names go to usage_site_daily when site history is on",
	"geoBlockReadOperation":       "not stored: read-back of the router's runtime country block chain before and after one apply; the active list is in geo_blocks",
	"opTriageDNS":                 "not stored: triage text shown once (allowed kind)",
	"wifiProbeOperation":          "not stored as a record: preflight check of the Wi-Fi package swap; its outcome is kept as a check line on the wifi_package_upgrades run",
	"wifiStagedListOperation":     "not stored as a record: safety check of the staged files; its outcome is kept as a step on the wifi_package_upgrades run",
	"portProbeFDBOperation":       "network_link_evidence: the learned port is stored as source=probe evidence by recordPortProbe, then the resolver writes network_links",
	"wifiReadbackOperation":       "not stored as a record: read-back after the swap; its outcome is kept on the wifi_package_upgrades run",
	"wifiFeedDiagOperation":       "not stored as a record: read-only cause of a failed package list refresh; shown once as the job's failure text",
	"wifiStatusOperation":         "not stored as a record: Wi-Fi up/down after the swap; its outcome is kept on the wifi_package_upgrades run",
	"opUCIGet":                    "not stored: one option re-read right before a single-setting write; the apply stores the full config",
	"opUCIGetHosts":               "not stored: a slice of the dhcp config for a preview or an automatic check; the store holds the full config and refuses partial text (R28)",
	"opUCIGetInterfaces":          "not stored: a slice of the network config for a preview or an automatic check; the store holds the full config and refuses partial text (R28)",
	"opUCIConfigExists":           "not stored: whether a UCI package file exists, so a missing one reads as empty during a section add",
	"opUCIGetConfig":              "not stored: live section IDs and order for batch section ops; the apply stores the full config",
	"usteerPkgEnvOperation":       "not stored: one-shot package manager and arch check to match a confirmed nrsyncd package source during usteer setup",
	"usteerStateOperation":        "wifi_usteer_setup and wifi / neighbour sync (ingestUsteerState)",
}

// writeOperations are sent through runWrite and change the device or its rpcd session.
var writeOperations = map[string]bool{
	"opUCISet": true, "opUCIAdd": true, "opUCIEnsureConfig": true, "opUCIDelete": true, "opUCIRevert": true, "opUCIOrder": true, "opUCIApply": true, "opUCIConfirm": true, "opUCIRollback": true,
	"wifiRadioRestartOperation": true,
	"opSessionCreate":           true, "opSessionGrant": true, "opSessionDestroy": true,
}

// operationName names the operation an argument stands for: an identifier (unwrapped from
// withTimeout), healthOperations[i], or readOperation("id", ...). "" for a local variable.
func operationName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		if strings.HasSuffix(x.Name, "Operation") || (strings.HasPrefix(x.Name, "op") && len(x.Name) > 2 && x.Name[2] >= 'A' && x.Name[2] <= 'Z') {
			return x.Name
		}
	case *ast.IndexExpr:
		if id, ok := x.X.(*ast.Ident); ok && strings.HasSuffix(id.Name, "Operations") {
			return id.Name
		}
	case *ast.CallExpr:
		id, ok := x.Fun.(*ast.Ident)
		if !ok {
			return ""
		}
		if id.Name == "withTimeout" && len(x.Args) == 2 {
			return operationName(x.Args[1])
		}
		if id.Name == "readOperation" && len(x.Args) > 0 {
			if lit, ok := x.Args[0].(*ast.BasicLit); ok {
				return "readOperation:" + strings.Trim(lit.Value, `"`)
			}
		}
	}
	return ""
}

func TestEveryReadOperationHasABucket(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) == 0 {
				return true
			}
			sel, ok := c.Fun.(*ast.SelectorExpr)
			if !ok || !sessionReadMethods[sel.Sel.Name] {
				return true
			}
			if op := operationName(c.Args[0]); op != "" && !writeOperations[op] {
				seen[op] = fset.Position(c.Pos()).String()
			}
			return true
		})
	}
	var names []string
	for op := range seen {
		names = append(names, op)
	}
	sort.Strings(names)
	for _, op := range names {
		if readOperationBucket[op] == "" {
			t.Errorf("%s (%s) is read from a device but has no entry in readOperationBucket: name the store bucket its answer goes to, or why it is not stored (docs/device-data.md 9.2)", op, seen[op])
		}
	}
	for op := range readOperationBucket {
		if seen[op] == "" {
			t.Errorf("readOperationBucket lists %s, which is no longer read from a device", op)
		}
	}
}
