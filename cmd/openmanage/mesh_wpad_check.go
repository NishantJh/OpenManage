package main

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
)

// OB6a: every node that joins a mesh must run the same full wpad build, name and version.
// Mixed wpad builds broke the SAE data path in the lab (2026-11-21). This is a read-only check
// over the stored package bucket: no device is contacted and nothing is installed.

type nodePackages struct {
	DeviceID string
	Name     string
	Wpad     string
	Version  string
	Known    bool
}

type meshWpadNode struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	State    string `json:"state"` // ok, basic_or_mini, mixed_build, unknown
	Detail   string `json:"detail"`
}

type meshWpadResult struct {
	Ready   bool           `json:"ready"`
	Nodes   []meshWpadNode `json:"nodes"`
	Message string         `json:"message"`
	// Target is the build the others run (or the first full build) for the upgrade action.
	Target      string `json:"target,omitempty"`
	TargetBuild string `json:"target_build,omitempty"`
}

// meshWpadCheck classifies every node and requires one identical full build on all of them.
func meshWpadCheck(nodes []nodePackages) meshWpadResult {
	out := meshWpadResult{Nodes: []meshWpadNode{}}
	if len(nodes) == 0 {
		out.Message = "Add the access points that will join the mesh first."
		return out
	}
	reference := ""
	referenceVersion := ""
	for _, n := range nodes {
		node := meshWpadNode{DeviceID: n.DeviceID, Name: n.Name}
		switch {
		case !n.Known || n.Wpad == "":
			node.State = "unknown"
			node.Detail = "the stored packages do not name a Wi-Fi package yet; refresh this device"
		case !wifiPackageFull[n.Wpad]:
			node.State = "basic_or_mini"
			node.Detail = n.Wpad + " is not a full build"
			if reference == "" {
				reference, referenceVersion = fullTargetFor(n.Wpad), ""
			}
		default:
			if reference == "" {
				reference, referenceVersion = n.Wpad, n.Version
			}
			if n.Wpad == reference && n.Version == referenceVersion {
				node.State = "ok"
				node.Detail = n.Wpad + " " + n.Version
			} else {
				node.State = "mixed_build"
				node.Detail = n.Wpad + " " + n.Version + ", others run " + reference + " " + referenceVersion
			}
		}
		out.Nodes = append(out.Nodes, node)
	}
	out.Target = reference
	out.TargetBuild = referenceVersion
	out.Ready = true
	for _, n := range out.Nodes {
		if n.State != "ok" {
			out.Ready = false
			break
		}
	}
	if out.Ready {
		out.Message = "All mesh nodes run " + reference + " " + referenceVersion + "."
		return out
	}
	if reference == "" {
		out.Message = "Both access points must run the same full Wi-Fi package. Neither node has a full build yet; pick one build for both."
	} else {
		bad := ""
		for _, n := range out.Nodes {
			if n.State != "ok" {
				bad = n.Name + " has " + n.Detail
				break
			}
		}
		out.Message = "Both access points must run the same full Wi-Fi package. " + bad + "."
	}
	return out
}

func fullTargetFor(name string) string {
	if target, ok := wifiPackageVariants[name]; ok {
		return target
	}
	return ""
}

// meshNodes reads every access point's stored wpad package. A node with no stored package is
// unknown, never assumed fine.
func (a *app) meshNodes(ctx context.Context) ([]nodePackages, error) {
	rows, err := a.db.Query(ctx, `SELECT id::text, name FROM devices
		WHERE role IN ('ap','access_point') ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var nodes []nodePackages
	for rows.Next() {
		var n nodePackages
		if err := rows.Scan(&n.DeviceID, &n.Name); err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range nodes {
		var name string
		var fields []byte
		err := a.db.QueryRow(ctx, `SELECT key, fields FROM device_records
			WHERE device_id=$1 AND category='device' AND entity='package' AND key LIKE 'wpad-%'
			ORDER BY key LIMIT 1`, nodes[i].DeviceID).Scan(&name, &fields)
		if err != nil {
			continue
		}
		var doc struct {
			Version string `json:"version"`
		}
		_ = json.Unmarshal(fields, &doc)
		nodes[i].Wpad, nodes[i].Version, nodes[i].Known = name, doc.Version, true
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Name == nodes[j].Name {
			return nodes[i].DeviceID < nodes[j].DeviceID
		}
		return nodes[i].Name < nodes[j].Name
	})
	return nodes, nil
}

// meshBlockReason returns the plain reason a mesh apply must wait, or "" when ready.
func meshBlockReason(r meshWpadResult) string {
	if r.Ready {
		return ""
	}
	msg := strings.TrimSpace(r.Message)
	if msg == "" {
		msg = "mesh nodes do not all run the same full Wi-Fi package"
	}
	return msg
}
