package main

import (
	"strings"
	"testing"
)

func fullAPPlan(t *testing.T) (uciConfig, setupPlan) {
	t.Helper()
	cfg := mustCfg(t, freshAX23)
	in := apAnswers()
	in.Timezone, in.ZoneName = "GMT0BST,M3.5.0/1,M10.5.0", "Europe/London"
	return cfg, buildSetupPlan(setupRoleAP, cfg, 0, in)
}

// Every item the plan can make must be something the settings engine accepts, or the apply
// would stop half way for a plan the preview showed as fine.
func TestEveryPlanItemIsAnEngineSetting(t *testing.T) {
	t.Parallel()
	cfg, plan := fullAPPlan(t)
	stages := splitSetupPlan(cfg, plan.Items, map[string]bool{})
	for _, list := range [][]setupItem{stages.Device, stages.Networks, stages.Address} {
		items, msg := setupBatchItems(cfg, list, setupRoleAP)
		if msg != "" {
			t.Fatalf("%s", msg)
		}
		if len(items) == 0 && len(list) > 0 {
			t.Fatalf("all dropped: %+v", list)
		}
	}
	if len(stages.Secrets) != 2 {
		t.Fatalf("two networks need a password each: %v", stages.Secrets)
	}
}

func TestSplitSendsEachItemToOneStage(t *testing.T) {
	t.Parallel()
	cfg, plan := fullAPPlan(t)
	stages := splitSetupPlan(cfg, plan.Items, map[string]bool{})
	total := len(stages.Device) + len(stages.Networks) + len(stages.Address) + len(stages.Secrets)
	if total != len(plan.Items) {
		t.Fatalf("%d items, %d placed", len(plan.Items), total)
	}
	for _, it := range stages.Address {
		if !strings.HasPrefix(it.Key, "network.") {
			t.Fatalf("address stage holds %s", it.Key)
		}
	}
	for _, it := range stages.Networks {
		if strings.HasSuffix(it.Key, ".key") {
			t.Fatalf("a password reached a non-secret stage: %s", it.Key)
		}
	}
}

func TestUntickedPasswordDropsTheWholeNetwork(t *testing.T) {
	t.Parallel()
	cfg, plan := fullAPPlan(t)
	skip := map[string]bool{"wireless.default_radio0.key": true}
	stages := splitSetupPlan(cfg, plan.Items, skip)
	for _, it := range stages.Networks {
		if strings.Contains(it.Key, "default_radio0.") {
			t.Fatalf("network written without its password: %s", it.Key)
		}
	}
	if _, ok := stages.Secrets["default_radio0"]; ok || len(stages.Dropped) == 0 {
		t.Fatalf("secrets %v dropped %v", stages.Secrets, stages.Dropped)
	}
	if _, ok := stages.Secrets["default_radio1"]; !ok {
		t.Fatal("the other network lost its password step")
	}
}

func TestSetupKeyMapsSystemOptions(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"system.@system[0].hostname": "system.hostname",
		"system.@system[0].timezone": "system.timezone",
		"wireless.radio0.channel":    "wireless.radio0.channel",
	} {
		if got := setupSettingKey(in); got != want {
			t.Fatalf("%s -> %s", in, got)
		}
	}
}

func TestSetupBatchRefusesWhatTheEngineRefuses(t *testing.T) {
	t.Parallel()
	cfg := mustCfg(t, freshAX23)
	if _, msg := setupBatchItems(cfg, []setupItem{{Key: "system.@system[0].ttylogin", Label: "TTY", After: "1"}}, setupRoleAP); msg == "" {
		t.Fatal("an unknown setting was accepted")
	}
	if _, msg := setupBatchItems(cfg, []setupItem{{Key: "wireless.radio0.channel", Label: "Channel", After: "abc"}}, setupRoleAP); msg == "" {
		t.Fatal("a bad channel was accepted")
	}
	if items, msg := setupBatchItems(cfg, []setupItem{{Key: "wireless.radio0.band", Label: "Band", After: "2g"}}, setupRoleAP); msg == "" && len(items) == 0 {
		t.Log("band is not a catalog field; refused or dropped")
	}
}

func TestNetworkStageItemsNeedUnlock(t *testing.T) {
	t.Parallel()
	cfg, plan := fullAPPlan(t)
	stages := splitSetupPlan(cfg, plan.Items, map[string]bool{})
	items, _ := setupBatchItems(cfg, stages.Networks, setupRoleAP)
	for _, it := range items {
		f, _ := settingsField(it.Setting)
		if f.UnlockRequired && it.OldValue != "" && !it.UnlockExisting {
			t.Fatalf("%s needs its unlock tick", it.Setting)
		}
	}
}
