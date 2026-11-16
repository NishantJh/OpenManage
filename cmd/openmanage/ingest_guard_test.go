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
	"revalidateACDecisions":  "safety re-check right before a write; the apply that follows ingests",
	"exportDeviceConfigText": "helper: every caller stores the text through ingestLiveExport",
	"collectHealthDetail":    "helper: the health handler stores it through ingestHealthDetail",
	"restoreDeviceBackup":    "restore: the run ends in ingestConfigExportAs source restore",
	"restoreOnDevice":        "restore helper: reads board and boot id around the write; result ingested by restoreDeviceBackup",
	"verifyAfterRestore":     "safety re-check after a write; restore ingests the final export",
	"readConfigCheck":        "poll: its result goes through ingestOutsideChange and the poll's own ingest",
	"readDeviceNow":          "refresh: refreshDeviceWith stores the read through ingestConfigExportAs and ingestFactsAs",
	"postFlashHealth":        "post-flash check; the flash run stores a snapshot through captureSnapshotAs source flash",
	"guestPassTarget":        "interface name for a guest write; the write path stores the new config afterwards",
	"monitorDevice":          "poll: returns inventory and config check; its caller ingests both",
	"readNrsyncdNeighbors":   "helper: its caller stores the counts through ingestNeighSync",
	"runInternetDownChecks":  "triage text shown once (allowed kind)",
	"pollUsage":              "Traffic bucket: counters written to usage_* in the same function",
	"pollDeviceUsage":        "Traffic bucket: totals written to usage_* in the same function",
	"decideWifiOutcome":      "Wi-Fi package upgrade: manifests reach ingestManifest through the run hook h.Inventory",
	"pollWifiSwap":           "Wi-Fi package upgrade: manifests reach ingestManifest through the run hook h.Inventory",
	"runWifiPackageUpgrade":  "Wi-Fi package upgrade: manifests reach ingestManifest through the run hook h.Inventory",
	"wifiPackagePreflight":   "Wi-Fi package upgrade: both callers store pf.Manifest (ingestManifest, h.Inventory)",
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
	_, all := deviceReaders(t)
	for name := range ingestReaderNotStored {
		if !all[name] {
			t.Errorf("ingestReaderNotStored lists %s, which no longer exists", name)
		}
	}
}
