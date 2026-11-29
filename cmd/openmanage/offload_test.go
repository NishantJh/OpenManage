package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const offloadFixtureNSS = `@@board
{"model":{"id":"xiaomi,ax3600","name":"Xiaomi AIoT Router AX3600"}}
@@compat
xiaomi,ax3600` + "\x00" + `qcom,ipq8074
@@modules
ecm 450560 0 - Live 0x00000000
qca_nss_drv 1228800 2 ecm,qca_nss_dp, Live 0x00000000
qca_nss_dp 110592 1 qca_nss_drv, Live 0x00000000
ath11k_nss 24576 1 ath11k, Live 0x00000000
@@uci
flow_offloading=0
flow_offloading_hw=0
sqm_uci=0
ecm_uci=1
wed_uci=
@@sqm
@@iw
Interface wlan0
`

const offloadFixtureNSSMissingBuild = `@@board
{"model":{"id":"xiaomi,ax3600"}}
@@compat
xiaomi,ax3600` + "\x00" + `qcom,ipq8074
@@modules
ath11k 409600 0 - Live 0x00000000
@@uci
flow_offloading=0
flow_offloading_hw=0
sqm_uci=0
ecm_uci=
wed_uci=
@@sqm
@@iw
`

const offloadFixtureMT7621 = `@@board
{"model":{"id":"tplink,archer-ax23-v1"}}
@@compat
tplink,archer-ax23-v1` + "\x00" + `mediatek,mt7621
@@modules
mtk_ppe 45056 1 nf_flow_table_hw, Live 0x00000000
nf_flow_table_hw 16384 1 nft_flow_offload, Live 0x00000000
nft_flow_offload 16384 1 - Live 0x00000000
nf_flow_table 45056 2 mtk_ppe,nft_flow_offload, Live 0x00000000
@@uci
flow_offloading=1
flow_offloading_hw=1
sqm_uci=0
ecm_uci=
wed_uci=
@@sqm
enabled=0
running=0
@@iw
`

const offloadFixtureMT798x = `@@board
{"model":{"id":"glinet,gl-mt6000"}}
@@compat
glinet,gl-mt6000` + "\x00" + `mediatek,mt7986a
@@modules
mtk_ppe 61440 1 mtk_wed, Live 0x00000000
mtk_wed 77824 2 mt7915e, Live 0x00000000
nft_flow_offload 16384 0 - Live 0x00000000
@@uci
flow_offloading=1
flow_offloading_hw=1
sqm_uci=0
ecm_uci=
wed_uci=1
@@sqm
@@iw
`

const offloadFixtureSoftwareOnly = `@@board
{"model":{"id":"asus,rt-ac58u"}}
@@compat
asus,rt-ac58u` + "\x00" + `qcom,ipq4019
@@modules
nft_flow_offload 16384 1 - Live 0x00000000
nf_flow_table 45056 1 nft_flow_offload, Live 0x00000000
@@uci
flow_offloading=1
flow_offloading_hw=0
sqm_uci=0
ecm_uci=
wed_uci=
@@sqm
@@iw
`

const offloadFixtureNoEngine = `@@board
{"model":{"id":"tplink,archer-c7-v2"}}
@@compat
tplink,archer-c7-v2` + "\x00" + `qca,qca9558
@@modules
ath9k 147456 0 - Live 0x00000000
@@uci
flow_offloading=0
flow_offloading_hw=0
sqm_uci=1
ecm_uci=
wed_uci=
@@sqm
enabled=1
running=1
@@iw
`

func TestOffloadDetectCommandUsesOnlyStockTools(t *testing.T) {
	allowed := map[string]bool{
		"echo": true, "board": true, "cat": true, "etc": true, "json": true, "dev": true, "null": true,
		"compat": true, "proc": true, "device-tree": true, "compatible": true,
		"modules": true, "uci": true, "flow_offloading": true, "q": true, "get": true,
		"firewall": true, "defaults": true, "flow_offloading_hw": true, "sqm_uci": true,
		"sqm": true, "queue": true, "enabled": true, "ecm_uci": true, "ecm": true, "general": true,
		"wed_uci": true, "wireless": true, "wifi-device": true, "wed": true,
		"if": true, "x": true, "init": true, "d": true, "then": true, "running": true, "fi": true,
		"iw": true, "true": true,
	}
	for _, w := range regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`).FindAllString(offloadDetectOperation.command, -1) {
		if !allowed[w] {
			t.Errorf("offload detect command uses unexpected word %q", w)
		}
	}
}

func TestOffloadDetectCommandRunsInShell(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	out, err := exec.Command(sh, "-c", offloadDetectOperation.command).Output()
	if err != nil || !strings.HasPrefix(string(out), "@@board") {
		t.Fatalf("command must exit 0 and print @@board: %v %q", err, out)
	}
}

func TestParseOffloadDetectFixtures(t *testing.T) {
	t.Run("nss box", func(t *testing.T) {
		r := parseOffloadDetect(offloadFixtureNSS)
		if !r.Known || r.Chip != "qcom,ipq8074" {
			t.Fatalf("chip=%q known=%v", r.Chip, r.Known)
		}
		if !slices.Contains(r.EnginesPresent, "nss") || !slices.Contains(r.BuildSupports, "nss") || !slices.Contains(r.EngineActive, "nss") {
			t.Fatalf("unexpected nss sets: present=%v supports=%v active=%v", r.EnginesPresent, r.BuildSupports, r.EngineActive)
		}
		if !r.WifiOffload || r.SQMActive {
			t.Fatalf("wifi=%v sqm=%v", r.WifiOffload, r.SQMActive)
		}
	})

	t.Run("mt7621", func(t *testing.T) {
		r := parseOffloadDetect(offloadFixtureMT7621)
		if !r.Known || r.Chip != "mediatek,mt7621" {
			t.Fatalf("chip=%q known=%v", r.Chip, r.Known)
		}
		if !slices.Contains(r.EnginesPresent, "mtk_ppe") || !slices.Contains(r.BuildSupports, "mtk_ppe") || !slices.Contains(r.EngineActive, "mtk_ppe") {
			t.Fatalf("unexpected mt7621 sets: present=%v supports=%v active=%v", r.EnginesPresent, r.BuildSupports, r.EngineActive)
		}
		if !r.FlowOffloading || !r.FlowOffloadingHW || r.WifiOffload {
			t.Fatalf("flags sw=%v hw=%v wifi=%v", r.FlowOffloading, r.FlowOffloadingHW, r.WifiOffload)
		}
	})

	t.Run("mt798x", func(t *testing.T) {
		r := parseOffloadDetect(offloadFixtureMT798x)
		if !r.Known || r.Chip != "mediatek,mt7986a" {
			t.Fatalf("chip=%q known=%v", r.Chip, r.Known)
		}
		if !slices.Contains(r.BuildSupports, "mtk_ppe") || !slices.Contains(r.BuildSupports, "mtk_wed") || !r.WifiOffload {
			t.Fatalf("mt798x=%+v", r)
		}
	})

	t.Run("plain software", func(t *testing.T) {
		r := parseOffloadDetect(offloadFixtureSoftwareOnly)
		if !r.Known || r.Chip != "qcom,ipq4019" {
			t.Fatalf("sw=%+v", r)
		}
		if !slices.Equal(r.EnginesPresent, []string{"flow_offload"}) || !slices.Equal(r.EngineActive, []string{"flow_offload"}) {
			t.Fatalf("sw engines=%v active=%v", r.EnginesPresent, r.EngineActive)
		}
		if r.FlowOffloadingHW || r.WifiOffload {
			t.Fatalf("unexpected hw/wifi flags: %+v", r)
		}
	})

	t.Run("no engine preserves raw chip", func(t *testing.T) {
		r := parseOffloadDetect(offloadFixtureNoEngine)
		if !r.Known || r.Chip != "qca,qca9558" {
			t.Fatalf("no-engine=%+v", r)
		}
		if r.EnginesPresent == nil || len(r.EnginesPresent) != 0 || len(r.BuildSupports) != 0 || !r.SQMActive {
			t.Fatalf("expected empty engines and active sqm: %+v", r)
		}
	})

	t.Run("garbage output", func(t *testing.T) {
		for _, bad := range []string{"", "random garbage", "@@board\n{not json\n@@uci\nfoo=bar\n"} {
			r := parseOffloadDetect(bad)
			if r.Known || r.EnginesPresent == nil || len(r.EnginesPresent) != 0 {
				t.Fatalf("garbage %q produced %+v", bad, r)
			}
		}
	})
}

func TestOffloadRecordSerializationRoundTrip(t *testing.T) {
	in := parseOffloadDetect(offloadFixtureMT798x)
	rec := offloadToDeviceRecord(in)
	if rec.Category != "system" || rec.Entity != "offload" || rec.Key != "state" {
		t.Fatalf("unexpected record key: %+v", rec)
	}
	now := time.Now().UTC().Truncate(time.Second)
	out := offloadFromDeviceRecord(rec, now)
	if !out.Known || out.Chip != in.Chip || !slices.Equal(out.BuildSupports, in.BuildSupports) || !out.ReadAt.Equal(now) {
		t.Fatalf("round trip mismatch: got %+v want %+v", out, in)
	}
	noEng := parseOffloadDetect(offloadFixtureNoEngine)
	noEngOut := offloadFromDeviceRecord(offloadToDeviceRecord(noEng), now)
	if noEngOut.EnginesPresent == nil || len(noEngOut.EnginesPresent) != 0 {
		t.Fatalf("empty engines_present did not round-trip: %+v", noEngOut)
	}
}

func TestRecommendOffload(t *testing.T) {
	t.Run("nss router", func(t *testing.T) {
		rec := recommendOffload(offloadInput{
			Role:                 "router",
			Offload:              parseOffloadDetect(offloadFixtureNSS),
			HasPolicyOrPerClient: true,
		})
		if rec.Wired != offloadRecommendOn || rec.Wifi != offloadRecommendOn {
			t.Fatalf("nss rec=%+v", rec)
		}
		if len(rec.Tradeoffs) < 5 {
			t.Fatalf("expected full tradeoffs list, got %v", rec.Tradeoffs)
		}
	})

	t.Run("nss hardware without build support", func(t *testing.T) {
		rec := recommendOffload(offloadInput{
			Role:    "router",
			Offload: parseOffloadDetect(offloadFixtureNSSMissingBuild),
		})
		if rec.Wired != offloadNotAvailable || rec.Wifi != offloadNotAvailable || !strings.Contains(rec.UnsupportedReason, "no NSS") {
			t.Fatalf("missing build rec=%+v", rec)
		}
	})

	t.Run("sqm active forces recommend_off", func(t *testing.T) {
		off := parseOffloadDetect(offloadFixtureMT7621)
		rec := recommendOffload(offloadInput{
			Role:             "router",
			Offload:          off,
			SQMConfigEnabled: true,
		})
		if rec.Wired != offloadRecommendOff || !strings.Contains(strings.ToLower(rec.Reason), "smart queue") {
			t.Fatalf("sqm rec=%+v", rec)
		}
	})

	t.Run("per-device stats forces recommend_off", func(t *testing.T) {
		rec := recommendOffload(offloadInput{
			Role:             "router",
			Offload:          parseOffloadDetect(offloadFixtureSoftwareOnly),
			PerDeviceStatsOn: true,
		})
		if rec.Wired != offloadRecommendOff || !strings.Contains(strings.ToLower(rec.Reason), "per-device") {
			t.Fatalf("stats rec=%+v", rec)
		}
	})

	t.Run("access point never recommends wired", func(t *testing.T) {
		rec := recommendOffload(offloadInput{
			Role:    "access_point",
			Offload: parseOffloadDetect(offloadFixtureMT798x),
		})
		if rec.Wired != offloadNotAvailable || rec.Wifi != offloadRecommendOn {
			t.Fatalf("ap mt798x rec=%+v", rec)
		}
		recPlain := recommendOffload(offloadInput{
			Role:    "access_point",
			Offload: parseOffloadDetect(offloadFixtureMT7621),
		})
		if recPlain.Wired != offloadNotAvailable || recPlain.Wifi != offloadNotAvailable {
			t.Fatalf("ap mt7621 rec=%+v", recPlain)
		}
	})

	t.Run("unknown or no engine", func(t *testing.T) {
		rec := recommendOffload(offloadInput{
			Role:    "router",
			Offload: parseOffloadDetect(offloadFixtureNoEngine),
		})
		if rec.Wired != offloadNotAvailable || rec.Wifi != offloadNotAvailable || rec.UnsupportedReason == "" {
			t.Fatalf("no engine rec=%+v", rec)
		}
	})
}

func TestValidateOffloadApplyGuards(t *testing.T) {
	mt7621State := deviceOffloadResponse{
		Role:            "router",
		Offload:         parseOffloadDetect(offloadFixtureMT7621),
		SupportsWiredSW: true,
		SupportsWiredHW: true,
	}
	if code, _, sw, hw := validateOffloadApply(mt7621State, applyOffloadRequest{Wired: true}); code != 0 || !sw || !hw {
		t.Fatalf("mt7621 should allow hw wired: code=%d sw=%v hw=%v", code, sw, hw)
	}

	sqmState := mt7621State
	sqmState.SQMConfigEnabled = true
	if code, _, _, _ := validateOffloadApply(sqmState, applyOffloadRequest{Wired: true}); code != http.StatusConflict {
		t.Fatalf("sqm conflict code=%d, want 409", code)
	}

	unknownState := deviceOffloadResponse{
		Role:    "router",
		Offload: parseOffloadDetect(offloadFixtureNoEngine),
	}
	if code, msg, _, _ := validateOffloadApply(unknownState, applyOffloadRequest{Wired: true}); code != http.StatusConflict || msg != offloadUnsupportedMsg {
		t.Fatalf("unsupported code=%d msg=%q", code, msg)
	}

	apState := deviceOffloadResponse{
		Role:    "access_point",
		Offload: parseOffloadDetect(offloadFixtureMT798x),
	}
	if code, _, _, _ := validateOffloadApply(apState, applyOffloadRequest{Wired: true}); code != http.StatusConflict {
		t.Fatalf("ap wired code=%d, want 409", code)
	}

	if code, _, _, _ := validateOffloadApply(mt7621State, applyOffloadRequest{Wifi: true, AcknowledgeDisconnect: false}); code != http.StatusBadRequest {
		t.Fatalf("wifi without ack code=%d, want 400", code)
	}
	if code, _, _, _ := validateOffloadApply(mt7621State, applyOffloadRequest{Wifi: true, AcknowledgeDisconnect: true}); code != http.StatusConflict {
		t.Fatalf("wifi on unproved hw code=%d, want 409", code)
	}

	swOnlyState := deviceOffloadResponse{
		Role:            "router",
		Offload:         parseOffloadDetect(offloadFixtureSoftwareOnly),
		SupportsWiredSW: true,
	}
	if code, _, sw, hw := validateOffloadApply(swOnlyState, applyOffloadRequest{Wired: true}); code != 0 || !sw || hw {
		t.Fatalf("sw only auto code=%d sw=%v hw=%v", code, sw, hw)
	}
	if code, _, _, _ := validateOffloadApply(swOnlyState, applyOffloadRequest{Wired: true, Mode: "hardware"}); code != http.StatusConflict {
		t.Fatalf("sw only requesting hardware code=%d, want 409", code)
	}
}

func TestOffloadEndpointsStoreAndRefusals(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	if _, err := db.Exec(ctx, "UPDATE devices SET role='router' WHERE id=$1", deviceID); err != nil {
		t.Fatal(err)
	}

	// Store an MT7621 offload record with SQM inactive.
	off := parseOffloadDetect(offloadFixtureMT7621)
	a.ingestOffloadFacts(ctx, ingestSourcePoll, deviceID, off)

	// GET returns stored state and recommendation with zero SSH.
	req := httptest.NewRequest(http.MethodGet, "/api/devices/"+deviceID+"/offload", nil)
	req.SetPathValue("id", deviceID)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: roleReadonly}))
	rec := httptest.NewRecorder()
	a.getDeviceOffload(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /offload status=%d body=%s", rec.Code, rec.Body.String())
	}
	var got deviceOffloadResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Offload.Known || got.Offload.Chip != "mediatek,mt7621" || !got.SupportsWiredHW || got.Recommendation.Wired != offloadRecommendOn {
		t.Fatalf("unexpected GET payload: %+v", got)
	}

	// Readonly user cannot POST apply.
	postReq := httptest.NewRequest(http.MethodPost, "/api/devices/"+deviceID+"/offload", bytes.NewBufferString(`{"wired":true}`))
	postReq.SetPathValue("id", deviceID)
	postReq = postReq.WithContext(context.WithValue(postReq.Context(), userContextKey, authUser{ID: userID, Role: roleReadonly}))
	postRec := httptest.NewRecorder()
	a.applyDeviceOffload(postRec, postReq)
	if postRec.Code != http.StatusForbidden {
		t.Fatalf("readonly POST status=%d, want 403", postRec.Code)
	}

	// Unsupported board refuses with 409 Conflict.
	a.ingestOffloadFacts(ctx, ingestSourcePoll, deviceID, parseOffloadDetect(offloadFixtureNoEngine))
	postReq = httptest.NewRequest(http.MethodPost, "/api/devices/"+deviceID+"/offload", bytes.NewBufferString(`{"wired":true}`))
	postReq.SetPathValue("id", deviceID)
	postReq = postReq.WithContext(context.WithValue(postReq.Context(), userContextKey, authUser{ID: userID, Role: roleAdmin}))
	postRec = httptest.NewRecorder()
	a.applyDeviceOffload(postRec, postReq)
	if postRec.Code != http.StatusConflict {
		t.Fatalf("unsupported POST status=%d body=%s, want 409", postRec.Code, postRec.Body.String())
	}

	// Wi-Fi offload without acknowledge_disconnect refuses with 400.
	postReq = httptest.NewRequest(http.MethodPost, "/api/devices/"+deviceID+"/offload", bytes.NewBufferString(`{"wifi":true,"acknowledge_disconnect":false}`))
	postReq.SetPathValue("id", deviceID)
	postReq = postReq.WithContext(context.WithValue(postReq.Context(), userContextKey, authUser{ID: userID, Role: roleAdmin}))
	postRec = httptest.NewRecorder()
	a.applyDeviceOffload(postRec, postReq)
	if postRec.Code != http.StatusBadRequest {
		t.Fatalf("missing ack POST status=%d body=%s, want 400", postRec.Code, postRec.Body.String())
	}
}
