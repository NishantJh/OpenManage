package main

import (
	"strings"
	"testing"
)

// LM2: when a later node fails, the earlier applied nodes are restored in reverse order.

func TestMeshUndoOpsNewMesh(t *testing.T) {
	ops := meshUndoOps(meshNodeUndo{Radio: "radio1", OldChannel: "36", MeshSection: "mesh_backhaul"})
	if len(ops) != 2 {
		t.Fatalf("ops = %+v", ops)
	}
	if ops[0].Kind != "set" || ops[0].Section != "radio1" || ops[0].Values["channel"] != "36" {
		t.Fatalf("channel restore = %+v", ops[0])
	}
	if ops[1].Kind != "delete_section" || ops[1].Section != "mesh_backhaul" {
		t.Fatalf("new mesh removal = %+v", ops[1])
	}
}

func TestMeshUndoOpsExistingMesh(t *testing.T) {
	ops := meshUndoOps(meshNodeUndo{Radio: "radio1", OldChannel: "auto", MeshSection: "mesh0",
		HadMesh: true, OldMesh: map[string]string{"mode": "mesh", "mesh_id": "old", "key": "old-key"}})
	if len(ops) != 2 || ops[1].Kind != "set" || ops[1].Section != "mesh0" {
		t.Fatalf("ops = %+v", ops)
	}
	if ops[1].Values["mesh_id"] != "old" || ops[1].Values["key"] != "old-key" {
		t.Fatalf("old mesh values = %+v", ops[1].Values)
	}
}

func TestMeshUndoOpsNoOldChannel(t *testing.T) {
	ops := meshUndoOps(meshNodeUndo{Radio: "radio1", MeshSection: "mesh_backhaul"})
	if len(ops) != 2 || ops[0].Kind != "delete_option" || ops[0].Option != "channel" {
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
