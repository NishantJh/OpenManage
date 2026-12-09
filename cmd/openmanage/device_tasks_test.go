package main

import (
	"strings"
	"testing"
)

func TestValidCronSchedule(t *testing.T) {
	good := []string{"0 3 * * *", "*/15 * * * *", "30 4 * * 1,3,5", "0 0 1 1 *", "0 9-17 * * 1-5", "5 4 * * 7"}
	bad := []string{"", "* * * *", "60 * * * *", "* 24 * * *", "0 0 0 * *", "0 0 * 13 *", "*/0 * * * *", "a * * * *", "5-2 * * * *", "0 0 * * 8", "@reboot", "0 0 * * * *"}
	for _, s := range good {
		if m := validCronSchedule(s); m != "" {
			t.Errorf("%q refused: %s", s, m)
		}
	}
	for _, s := range bad {
		if validCronSchedule(s) == "" {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestCronSpecBuild(t *testing.T) {
	cases := []struct {
		spec cronSpec
		want string
		ok   bool
	}{
		{cronSpec{Kind: "service", Name: "dnsmasq", Action: "restart"}, "/etc/init.d/dnsmasq restart", true},
		{cronSpec{Kind: "service", Name: "network", Action: "restart"}, "", false},
		{cronSpec{Kind: "service", Name: "firewall", Action: "stop"}, "", false},
		{cronSpec{Kind: "service", Name: "a b", Action: "start"}, "", false},
		{cronSpec{Kind: "service", Name: "sqm", Action: "enable"}, "", false},
		{cronSpec{Kind: "script", Path: "/root/backup.sh"}, "/root/backup.sh", true},
		{cronSpec{Kind: "script", Path: "/root/../etc/passwd"}, "", false},
		{cronSpec{Kind: "script", Path: "/tmp/x.sh"}, "", false},
		{cronSpec{Kind: "script", Path: "/root/a b"}, "", false},
		{cronSpec{Kind: "reboot"}, "/sbin/reboot", true},
		{cronSpec{Kind: "custom", Command: "uci commit; wifi reload"}, "uci commit; wifi reload", true},
		{cronSpec{Kind: "custom", Command: "echo a # b"}, "", false},
		{cronSpec{Kind: "custom", Command: "a\nb"}, "", false},
		{cronSpec{Kind: "custom", Command: ""}, "", false},
		{cronSpec{Kind: "other"}, "", false},
	}
	for _, c := range cases {
		got, msg := c.spec.build()
		if (msg == "") != c.ok || got != c.want {
			t.Errorf("%+v: got %q %q", c.spec, got, msg)
		}
	}
}

const sampleCrontab = "# OpenManage\n0 3 * * * /sbin/reboot\n# om-task: Restart DNS\n*/30 * * * * /etc/init.d/dnsmasq restart\n" +
	"MAILTO=x\n" + wifiScheduleTagPrefix + "main\n0 22 * * 1 /sbin/uci set wireless.a.disabled=1\n" + wifiScheduleTagEnd + "main\n" +
	"15 2 * * * /root/sync.sh\n15 2 * * * /root/sync.sh\n7 7 * * * echo hi\n"

func TestParseCrontab(t *testing.T) {
	jobs := parseCrontab(sampleCrontab)
	if len(jobs) != 6 {
		t.Fatalf("got %d jobs: %+v", len(jobs), jobs)
	}
	if jobs[0].Kind != "reboot" || jobs[1].Kind != "service" || jobs[1].Name != "dnsmasq" || jobs[1].Label != "Restart DNS" {
		t.Errorf("bad kinds: %+v %+v", jobs[0], jobs[1])
	}
	if jobs[2].ManagedBy != "Wi-Fi schedule" || jobs[3].ManagedBy != "" {
		t.Errorf("managed flag wrong: %+v %+v", jobs[2], jobs[3])
	}
	if jobs[3].Kind != "script" || jobs[3].Path != "/root/sync.sh" || jobs[5].Kind != "custom" {
		t.Errorf("script/custom wrong: %+v %+v", jobs[3], jobs[5])
	}
	if jobs[3].ID == jobs[4].ID {
		t.Error("two identical lines must get different ids")
	}
}

func TestApplyCronChange(t *testing.T) {
	jobs := parseCrontab(sampleCrontab)
	added, msg := applyCronChange(sampleCrontab, "add", "", "0 5 * * 1", "/sbin/reboot", "Weekly restart")
	if msg != "" || !strings.HasSuffix(added, "# om-task: Weekly restart\n0 5 * * 1 /sbin/reboot\n") {
		t.Fatalf("add: %q %q", added, msg)
	}
	del, msg := applyCronChange(sampleCrontab, "delete", jobs[1].ID, "", "", "")
	if msg != "" || strings.Contains(del, "dnsmasq") || strings.Contains(del, "Restart DNS") || !strings.Contains(del, "0 3 * * * /sbin/reboot") {
		t.Fatalf("delete should drop the line and its label only: %q %q", del, msg)
	}
	upd, msg := applyCronChange(sampleCrontab, "update", jobs[1].ID, "0 4 * * *", "/etc/init.d/dnsmasq reload", "")
	if msg != "" || !strings.Contains(upd, "0 4 * * * /etc/init.d/dnsmasq reload") || strings.Contains(upd, "Restart DNS") {
		t.Fatalf("update: %q %q", upd, msg)
	}
	if _, msg := applyCronChange(sampleCrontab, "delete", jobs[2].ID, "", "", ""); msg == "" {
		t.Error("a Wi-Fi schedule line must not be deletable here")
	}
	if _, msg := applyCronChange(sampleCrontab, "delete", "deadbeef0000", "", "", ""); msg == "" {
		t.Error("an unknown id must be refused")
	}
	dup, _ := applyCronChange(sampleCrontab, "delete", jobs[4].ID, "", "", "")
	if strings.Count(dup, "/root/sync.sh") != 1 {
		t.Errorf("only the second copy goes: %q", dup)
	}
	empty, _ := applyCronChange("0 3 * * * /sbin/reboot\n", "delete", parseCrontab("0 3 * * * /sbin/reboot\n")[0].ID, "", "", "")
	if empty != "" {
		t.Errorf("last delete should give an empty file: %q", empty)
	}
}

func TestStartupRisks(t *testing.T) {
	if r := startupRisks("# reboot\n/etc/init.d/foo start &\nlogger hi\nexit 0\n", true); len(r) != 0 {
		t.Errorf("safe script flagged: %v", r)
	}
	for _, c := range []string{"reboot", "/etc/init.d/network stop", "/etc/init.d/dropbear restart", "firstboot -y", "rm -rf /etc", "iptables -F", "passwd root", "uci set network.lan.ipaddr=1.2.3.4", "dd if=/x of=/dev/mtdblock1"} {
		if len(startupRisks(c, false)) == 0 {
			t.Errorf("%q not flagged", c)
		}
	}
	if len(startupRisks("while true; do foo; done", true)) == 0 || len(startupRisks("while true; do foo; done &", true)) != 0 {
		t.Error("blocking loop rule wrong")
	}
	if len(startupRisks("sleep 60", false)) != 0 {
		t.Error("blocking rule is for rc.local only")
	}
}

func TestParseTasksRead(t *testing.T) {
	out := "@@CRON\n0 3 * * * /sbin/reboot\n\n@@CRONSVC\nenabled\nrunning\n@@CLOCK\n14:05 IST\n@@RCLOCAL\n42\nabc123\n@@SCRIPTS\n/root/b.sh\n/root/a.sh\n/tmp/evil\n/root/../x"
	s, ok := parseTasksRead(out)
	if !ok || s.CronRaw != "0 3 * * * /sbin/reboot\n" || len(s.Cron) != 1 {
		t.Fatalf("cron: %+v", s)
	}
	if !s.Service.Present || !s.Service.Enabled || !s.Service.Running || s.Service.Clock != "14:05 IST" {
		t.Errorf("service: %+v", s.Service)
	}
	if !s.Startup.Exists || s.Startup.Size != 42 || s.Startup.Hash != "abc123" {
		t.Errorf("startup: %+v", s.Startup)
	}
	if len(s.Scripts) != 2 || s.Scripts[0] != "/root/a.sh" {
		t.Errorf("scripts: %v", s.Scripts)
	}
	empty, ok := parseTasksRead("@@CRON\n\n@@CRONSVC\nmissing\n@@CLOCK\n01:00 UTC\n@@RCLOCAL\nmissing\n@@SCRIPTS")
	if !ok || empty.CronRaw != "" || empty.Service.Present || empty.Startup.Exists {
		t.Errorf("empty device: %+v", empty)
	}
	if _, ok := parseTasksRead("garbage"); ok {
		t.Error("garbage must not parse")
	}
}

func TestTaskRecordsMaskSecrets(t *testing.T) {
	s, _ := parseTasksRead("@@CRON\n5 5 * * * curl -H 'Authorization: Bearer abcdef123456' https://x.example\n\n@@CRONSVC\nenabled\nrunning\n@@CLOCK\n01:00 UTC\n@@RCLOCAL\nmissing\n@@SCRIPTS")
	for _, r := range tasksRecords(s) {
		if r.Entity == entityCronJob && strings.Contains(r.Fields["command"], "abcdef123456") {
			t.Errorf("secret stored: %q", r.Fields["command"])
		}
	}
}

func TestTaskLabelHasNoCommand(t *testing.T) {
	l := taskLabel(cronChangeInput{Op: "add", Kind: "custom", Schedule: "0 1 * * *", Command: "curl secret-token"})
	if strings.Contains(l, "secret") || !strings.Contains(l, "custom") {
		t.Errorf("label %q", l)
	}
	if l := taskLabel(cronChangeInput{Op: "raw", Raw: "x"}); strings.Contains(l, "x ") {
		t.Errorf("raw label %q", l)
	}
}

func TestTaskOperationsAreFixed(t *testing.T) {
	for _, op := range []operation{tasksReadOperation, tasksCheckOperation, cronReadOperation, cronWriteOperation, cronRestoreOperation, rcLocalReadOperation, rcLocalWriteOperation, rcLocalRestoreOperation} {
		if len(op.Roles) != 1 || op.Roles[0] != roleAdmin {
			t.Errorf("%s must be admin only", op.Name)
		}
	}
}
