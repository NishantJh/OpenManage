package main

import (
	"context"
	"testing"
)

// LM4: the refresh runs the mesh probe and stores the peer count, so link_health reads the
// store instead of staying unknown.

func TestMeshRefreshStoresPeerAndLinkHealth(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO device_records(device_id,category,entity,key,fields,source,read_at)
		VALUES($1,'wifi',$2,'phy1-ap0/aa:bb:cc:dd:ee:01','{"signal":"-60","channel":"36"}'::jsonb,'test',NOW())`,
		ids["AP1"], entityNeighbourAP); err != nil {
		t.Fatal(err)
	}
	res := a.refreshDeviceWith(ctx, ids["AP1"], func(context.Context, string) (refreshRead, error) {
		return refreshRead{ConfigText: ingestWifiBase, Mesh: &meshUplink{
			Known: true, DefaultDev: "br-lan", DefaultKind: "bridge",
			GatewayPort: "lan1", PortKind: "wired", MeshSeen: true, MeshPeers: 1,
		}}, nil
	})
	if !res.OK {
		t.Fatalf("refresh failed: %+v", res)
	}
	var peers string
	if err := a.db.QueryRow(ctx, `SELECT fields->>'mesh_peers' FROM device_records
		WHERE device_id=$1 AND category='wifi' AND entity=$2`, ids["AP1"], entityMeshUplink).Scan(&peers); err != nil {
		t.Fatal(err)
	}
	if peers != "1" {
		t.Fatalf("stored mesh_peers = %q", peers)
	}
	view, err := a.buildMeshView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if view.LinkHealth.Status != "ok" {
		t.Fatalf("link health = %+v, want ok", view.LinkHealth)
	}
}

func TestMeshRefreshNoMeshStaysUnknown(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	res := a.refreshDeviceWith(ctx, ids["AP1"], func(context.Context, string) (refreshRead, error) {
		return refreshRead{ConfigText: ingestWifiBase, Mesh: &meshUplink{
			Known: true, DefaultDev: "br-lan", DefaultKind: "bridge",
			GatewayPort: "lan1", PortKind: "wired", MeshSeen: true, MeshPeers: 0,
		}}, nil
	})
	if !res.OK {
		t.Fatalf("refresh failed: %+v", res)
	}
	view, err := a.buildMeshView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if view.LinkHealth.Status != "unknown" || view.LinkHealth.Detail != "No Wi-Fi link has been set up yet." {
		t.Fatalf("link health = %+v, want the no-link line", view.LinkHealth)
	}
}
