package main

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// Every live read of a device's configuration or inventory reaches the store (docs/device-data.md
// S4). A function that runs one of these operations must also call an ingest helper, unless it is
// on the allow-list with the reason.
func TestLiveReadsReachTheStore(t *testing.T) {
	ops := map[string]bool{
		"settingsExportOperation": true, "configExportOperation": true,
		"wirelessExportOperation": true, "networkExportOperation": true,
		"firmwareInventoryOperation": true,
	}
	ingest := []string{"ingest", "captureSnapshot"}
	allow := map[string]string{
		"previewConfigBatchCheck":  "safety preview must stay live and is thrown away",
		"checkBatchLive":           "safety preview must stay live and is thrown away",
		"readConfigCheck":          "outside-change check; its text is ingested by the poll caller",
		"wifiPackagePreflight":     "free function; callers ingest pf.Manifest",
		"decideWifiOutcome":        "free function; returns the manifest, caller ingests",
		"wifiOldStillInstalled":    "stores the inventory through the run hook it is given (h.Inventory)",
		"takeFirmwareInventory":    "ingests via ingestInventoryFacts after its own transaction",
		"captureSnapshotAs":        "ends in ingestConfigExportAs",
		"captureFirmwareInventory": "calls takeFirmwareInventory",
		"readDeviceNow":            "returns the text; refreshDeviceWith ingests it",
	}
	files, _ := filepath.Glob("*.go")
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			runs, ingests := "", false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CallExpr:
					if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
						for _, name := range ingest {
							if strings.HasPrefix(sel.Sel.Name, name) {
								ingests = true
							}
						}
						if sel.Sel.Name == "run" {
							for _, arg := range x.Args {
								ast.Inspect(arg, func(m ast.Node) bool {
									if id, ok := m.(*ast.Ident); ok && ops[id.Name] {
										runs = id.Name
									}
									return true
								})
							}
						}
					}
				}
				return true
			})
			if runs == "" || ingests {
				continue
			}
			if _, ok := allow[fn.Name.Name]; ok {
				continue
			}
			// Reads inside a staged apply's Verify hook happen in the rollback window: the
			// follow-up capture after confirm stores them.
			if fn.Name.Name == "applyVLANBatch" || strings.Contains(f, "secret_change.go") || strings.Contains(f, "vlan_apply.go") || strings.Contains(f, "config_change_batch.go") {
				continue
			}
			t.Errorf("%s: %s runs %s but nothing ingests the result", f, fn.Name.Name, runs)
		}
	}
}

func TestLiveExportIsStoredAndOwnChangeIsNotDrift(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	a.ingestLiveExport(ctx, ingestSourceManual, deviceID, "", false, ingestWifiBase)
	var src string
	var recs int
	_ = db.QueryRow(ctx, `SELECT source FROM config_snapshots WHERE device_id=$1`, deviceID).Scan(&src)
	recs = countRecords(t, a, deviceID, `category='wifi'`)
	if src != ingestSourceManual || recs == 0 {
		t.Fatalf("source=%q wifi records=%d", src, recs)
	}
	a.ingestLiveExport(ctx, ingestSourceApply, deviceID, "", true, ingestWifiBase+"\nconfig system 'x'\n\toption hostname 'changed'\n")
	var drift bool
	_ = db.QueryRow(ctx, `SELECT drift FROM config_snapshots WHERE device_id=$1 ORDER BY id DESC LIMIT 1`, deviceID).Scan(&drift)
	if drift {
		t.Error("an own-change read was marked as drift")
	}
	a.ingestLiveExport(ctx, ingestSourceRefresh, deviceID, "", false, "not a uci export")
	var n int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM config_snapshots WHERE device_id=$1`, deviceID).Scan(&n)
	if n != 2 {
		t.Errorf("snapshots=%d, junk text must not be stored", n)
	}
}

func TestMeshAndNeighbourSyncFacts(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	a.ingestMeshUplink(ctx, ingestSourceRefresh, deviceID, meshUplink{Known: true, DefaultDev: "br-lan", GatewayPort: "lan1", MeshSeen: true, MeshPeers: 2})
	a.ingestMeshUplink(ctx, ingestSourceRefresh, deviceID, meshUplink{})
	a.ingestNeighSync(ctx, ingestSourceManual, deviceID, true, map[string]int{"phy0-ap0": 3})
	a.ingestNeighSync(ctx, ingestSourceRefresh, deviceID, true, nil)
	get := func(entity, field string) string {
		var v string
		_ = db.QueryRow(ctx, `SELECT COALESCE(fields->>$3,'') FROM device_records WHERE device_id=$1 AND entity=$2`, deviceID, entity, field).Scan(&v)
		return v
	}
	if get(entityMeshUplink, "mesh_peers") != "2" || get(entityMeshUplink, "gateway_port") != "lan1" {
		t.Error("mesh uplink not stored")
	}
	if get(entityNeighSync, "neighbours_phy0-ap0") != "3" || get(entityNeighSync, "running") != "true" {
		t.Error("a status-only read lost the stored neighbour counts")
	}
	// Config reads never delete these facts.
	a.ingestLiveExport(ctx, ingestSourceManual, deviceID, "", false, ingestWifiBase)
	if get(entityMeshUplink, "mesh_peers") != "2" {
		t.Error("a config read deleted a fact")
	}
}

func TestInventoryReadAfterOwnChangeIsOwn(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	a.ingestManifest(ctx, ingestSourceRefresh, deviceID, firmwareManifest{Release: "24.10.0", Packages: []firmwarePackage{{Name: "wpad-basic", Version: "1"}}})
	a.ingestManifest(ctx, ingestSourceApply, deviceID, firmwareManifest{Release: "24.10.0", Packages: []firmwarePackage{{Name: "wpad-mbedtls", Version: "2"}}})
	if n := countRecords(t, a, deviceID, `entity='package' AND key='wpad-mbedtls'`); n != 1 {
		t.Errorf("new package missing: %d", n)
	}
	if n := countRecords(t, a, deviceID, `entity='package' AND key='wpad-basic'`); n != 0 {
		t.Errorf("old package kept: %d", n)
	}
	var own int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM device_changes WHERE device_id=$1 AND source='apply' AND own_change`, deviceID).Scan(&own)
	if own == 0 {
		t.Error("package swap not recorded as OpenManage's own change")
	}
}
