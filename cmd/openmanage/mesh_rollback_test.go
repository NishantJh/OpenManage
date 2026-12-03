package main

import (
	"strings"
	"testing"
)

// LM2: when a later node fails, the earlier applied nodes are restored in reverse order.

func findUndoOp(ops []meshUndoOp, kind, section, option string) *meshUndoOp {
	for i := range ops {
		if ops[i].Kind == kind && ops[i].Section == section && ops[i].Option == option {
			return &ops[i]
		}
	}
	return nil
}

func TestMeshUndoOpsNewMesh(t *testing.T) {
	ops := meshUndoOps(meshNodeUndo{Radio: "radio1", OldChannel: "36", MeshSection: "mesh_backhaul"})
	if op := findUndoOp(ops, "set", "radio1", ""); op == nil || op.Values["channel"] != "36" {
		t.Fatalf("channel restore = %+v", ops)
	}
	if findUndoOp(ops, "delete_option", "radio1", "disabled") == nil {
		t.Fatalf("radio disabled (absent before) not removed: %+v", ops)
	}
	if findUndoOp(ops, "delete_section", "mesh_backhaul", "") == nil {
		t.Fatalf("new mesh not removed: %+v", ops)
	}
}

func TestMeshUndoOpsRestoresRadioDisabled(t *testing.T) {
	ops := meshUndoOps(meshNodeUndo{Radio: "radio1", OldChannel: "36", OldDisabled: "1", HadDisabled: true, MeshSection: "m"})
	var got string
	for _, op := range ops {
		if op.Kind == "set" && op.Section == "radio1" {
			if v, ok := op.Values["disabled"]; ok {
				got = v
			}
		}
	}
	if got != "1" {
		t.Fatalf("radio disabled not restored: %+v", ops)
	}
}

func TestMeshUndoOpsExistingMesh(t *testing.T) {
	ops := meshUndoOps(meshNodeUndo{Radio: "radio1", OldChannel: "auto", MeshSection: "mesh0",
		HadMesh: true, OldMesh: map[string]string{"mode": "mesh", "mesh_id": "old", "key": "old-key", "device": "radio1"}})
	set := findUndoOp(ops, "set", "mesh0", "")
	if set == nil || set.Values["mesh_id"] != "old" || set.Values["key"] != "old-key" || set.Values["device"] != "radio1" {
		t.Fatalf("old mesh values = %+v", ops)
	}
	// Keys the apply writes that were absent before are deleted (mesh_fwding, encryption, ...).
	for _, k := range []string{"mesh_fwding", "encryption", "network", "disabled"} {
		if findUndoOp(ops, "delete_option", "mesh0", k) == nil {
			t.Fatalf("%s not deleted: %+v", k, ops)
		}
	}
	for _, k := range []string{"key", "mode", "mesh_id", "device"} {
		if findUndoOp(ops, "delete_option", "mesh0", k) != nil {
			t.Fatalf("%s deleted though it existed before", k)
		}
	}
}

func TestMeshUndoOpsDeletesNewKey(t *testing.T) {
	ops := meshUndoOps(meshNodeUndo{Radio: "radio1", MeshSection: "mesh0", HadMesh: true,
		OldMesh: map[string]string{"mode": "mesh", "mesh_id": "old"}})
	if findUndoOp(ops, "delete_option", "mesh0", "key") == nil {
		t.Fatalf("new passphrase stays after undo: %+v", ops)
	}
}

func TestMeshUndoOpsNoOldChannel(t *testing.T) {
	ops := meshUndoOps(meshNodeUndo{Radio: "radio1", MeshSection: "mesh_backhaul"})
	if findUndoOp(ops, "delete_option", "radio1", "channel") == nil {
		t.Fatalf("ops = %+v", ops)
	}
}

func TestMeshRollbackOrder(t *testing.T) {
	got := meshRollbackOrder([]meshNodeUndo{{DeviceID: "ap1"}, {DeviceID: "ap2"}, {DeviceID: "ap3"}})
	if len(got) != 3 || got[0] != "ap3" || got[1] != "ap2" || got[2] != "ap1" {
		t.Fatalf("order = %v", got)
	}
}

func TestMarkMeshNodesRolledBack(t *testing.T) {
	results := []meshApplyNodeResult{
		{DeviceID: "ap1", Name: "Hall AP", Status: "applied", UnplugReady: true},
		{DeviceID: "ap2", Name: "Kitchen AP", Status: "failed", Detail: "node 2 failed"},
	}
	markMeshNodesRolledBack(results, []string{"ap1"}, "applied", "")
	if len(results) != 2 {
		t.Fatalf("both nodes must stay in the response: %+v", results)
	}
	if results[0].Status != "rolled_back" || results[0].UnplugReady {
		t.Fatalf("earlier node = %+v", results[0])
	}
	if !strings.Contains(results[0].Detail, "earlier node") {
		t.Fatalf("detail = %q", results[0].Detail)
	}
	if results[1].Status != "failed" {
		t.Fatalf("later node changed: %+v", results[1])
	}
}

func TestMarkMeshNodesRolledBackFailure(t *testing.T) {
	results := []meshApplyNodeResult{{DeviceID: "ap1", Name: "Hall AP", Status: "applied"}}
	markMeshNodesRolledBack(results, []string{"ap1"}, "failed", "device unreachable")
	if results[0].Status != "failed" || !strings.Contains(results[0].Detail, "could not be rolled back") {
		t.Fatalf("failed undo = %+v", results[0])
	}
}

func TestMeshSTPRestorePlan(t *testing.T) {
	t.Parallel()
	if need, _, _ := meshSTPRestorePlan(meshNodeUndo{}); need {
		t.Fatal("STP not changed by the apply must not be touched")
	}
	need, set, val := meshSTPRestorePlan(meshNodeUndo{STPChanged: true, HadSTP: true, OldSTP: "0"})
	if !need || !set || val != "0" {
		t.Fatalf("old stp=0 not restored: %v %v %q", need, set, val)
	}
	need, set, _ = meshSTPRestorePlan(meshNodeUndo{STPChanged: true})
	if !need || set {
		t.Fatalf("absent stp option must be removed: %v %v", need, set)
	}
}
