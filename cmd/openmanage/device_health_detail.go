package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	healthDetailTimeout = 5 * time.Second
	// healthDetailMinLeft is the time that must remain on the request before the
	// optional detail runs, so persisting the check result is never starved.
	healthDetailMinLeft = 10 * time.Second
)

func withTimeout(d time.Duration, op operation) operation {
	op.Timeout = d
	return op
}

// healthDetailOperation is one fixed, read-only command that reports RAM, CPU load,
// temperature, flash and /tmp use, and the state of a short list of services. It
// tolerates missing files (no sensor, no such service) by printing nothing for them.
// Services are checked only if their init script exists and is enabled. The firewall
// is left out: firewall4 applies nftables rules once and has no process to find.
// dnsmasq is checked only if a dhcp dnsmasq section exists: an AP has none, and
// procd then reports it active with no instances (a false warning, lab 2026-11-21).
var healthDetailOperation = withTimeout(healthDetailTimeout, readOperation("health_detail", "Resource detail",
	`awk '/^MemTotal:/{t=$2}/^MemAvailable:/{a=$2}END{print "mem",t,a}' /proc/meminfo; `+
		`echo "load $(cut -d' ' -f1-3 /proc/loadavg)"; `+
		`echo "cpus $(grep -c '^processor' /proc/cpuinfo)"; `+
		`for f in /sys/class/thermal/thermal_zone*/temp /sys/class/hwmon/hwmon*/temp*_input; do [ -r "$f" ] && echo "temp $(cat "$f")"; done; `+
		// The sensor's own limits (kernel trip points of type hot/critical, hwmon tempN_crit).
		`for f in /sys/class/thermal/thermal_zone*/trip_point_*_type; do case "$(cat "$f")" in critical|hot) [ -r "${f%_type}_temp" ] && echo "limit $(cat "${f%_type}_temp")";; esac; done; `+
		`for f in /sys/class/hwmon/hwmon*/temp*_crit; do [ -r "$f" ] && echo "limit $(cat "$f")"; done; `+
		`df -k /overlay | awk 'NR==2{print "overlay",$2,$3}'; `+
		`df -k /tmp | awk 'NR==2{print "tmp",$2,$3}'; `+
		`for s in dropbear network dnsmasq odhcpd uhttpd usteer watchcat; do `+
		`[ -x /etc/init.d/$s ] && /etc/init.d/$s enabled && { [ "$s" != dnsmasq ] || [ -n "$(uci -q get dhcp.@dnsmasq[0])" ]; } && { /etc/init.d/$s running && echo "svc $s up" || echo "svc $s down"; }; done; true`))

type healthStorage struct {
	SizeKB      int64 `json:"size_kb"`
	UsedKB      int64 `json:"used_kb"`
	UsedPercent int   `json:"used_percent"`
}

type healthService struct {
	Name    string `json:"name"`
	Running bool   `json:"running"`
}

// healthDetail is the parsed, bounded form of the health_detail output. Absent fields
// mean the device did not report them.
type healthDetail struct {
	MemTotalKB   int64     `json:"mem_total_kb"`
	MemAvailKB   int64     `json:"mem_available_kb"`
	MemUsedPct   int       `json:"mem_used_percent"`
	Load         []float64 `json:"load,omitempty"`
	CPUs         int       `json:"cpus,omitempty"`
	TemperatureC *float64  `json:"temperature_c,omitempty"`
	// TemperatureLimitC is the lowest hot or critical limit the sensors report; the warning
	// point is derived from it (see tempWarnC). Absent when the kernel exposes none.
	TemperatureLimitC *float64        `json:"temperature_limit_c,omitempty"`
	Overlay           *healthStorage  `json:"overlay,omitempty"`
	Tmp               *healthStorage  `json:"tmp,omitempty"`
	Services          []healthService `json:"services,omitempty"`
	Warnings          []string        `json:"warnings,omitempty"`
}

const (
	healthWarnMemPct     = 90
	healthWarnStoragePct = 85
	healthWarnTempC      = 80.0
	// healthWarnLoadPerCPU is the 5 minute load per core that means work is queuing.
	healthWarnLoadPerCPU = 1.5
	maxHealthServices    = 16
)

func parseKB(s string) (int64, bool) {
	v, err := strconv.ParseInt(s, 10, 64)
	return v, err == nil && v >= 0
}

func storageFrom(f []string) *healthStorage {
	if len(f) != 3 {
		return nil
	}
	size, ok1 := parseKB(f[1])
	used, ok2 := parseKB(f[2])
	if !ok1 || !ok2 || size == 0 || used > size {
		return nil
	}
	return &healthStorage{SizeKB: size, UsedKB: used, UsedPercent: int(used * 100 / size)}
}

// tempWarnC is the temperature that earns a warning: 80 °C by default (the usual sustained
// ceiling for consumer router SoCs), or 10 °C under the sensor's own hot/critical limit when
// that is lower, so boards with a 70 °C trip point warn early enough.
func tempWarnC(limit *float64) float64 {
	if limit != nil && *limit-10 < healthWarnTempC {
		return *limit - 10
	}
	return healthWarnTempC
}

// parseHealthDetail reads the health_detail output. Unknown or malformed lines are
// skipped; it never fails, so odd firmware cannot break a health check.
func parseHealthDetail(out string) healthDetail {
	var d healthDetail
	var temps []float64
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "mem":
			if len(f) == 3 {
				total, ok1 := parseKB(f[1])
				avail, ok2 := parseKB(f[2])
				if ok1 && ok2 && total > 0 && avail <= total {
					d.MemTotalKB, d.MemAvailKB = total, avail
					d.MemUsedPct = int((total - avail) * 100 / total)
				}
			}
		case "load":
			if len(f) == 4 {
				for _, s := range f[1:] {
					if v, err := strconv.ParseFloat(s, 64); err == nil && v >= 0 {
						d.Load = append(d.Load, v)
					}
				}
				if len(d.Load) != 3 {
					d.Load = nil
				}
			}
		case "cpus":
			if len(f) == 2 {
				if n, err := strconv.Atoi(f[1]); err == nil && n > 0 && n <= 1024 {
					d.CPUs = n
				}
			}
		case "temp":
			if len(f) == 2 {
				if m, err := strconv.ParseInt(f[1], 10, 64); err == nil && m > 0 && m < 200000 {
					temps = append(temps, float64(m)/1000)
				}
			}
		case "limit":
			if len(f) == 2 {
				if m, err := strconv.ParseInt(f[1], 10, 64); err == nil && m >= 40000 && m < 200000 {
					v := float64(m) / 1000
					if d.TemperatureLimitC == nil || v < *d.TemperatureLimitC {
						d.TemperatureLimitC = &v
					}
				}
			}
		case "overlay":
			d.Overlay = storageFrom(f)
		case "tmp":
			d.Tmp = storageFrom(f)
		case "svc":
			if len(f) == 3 && len(d.Services) < maxHealthServices && (f[2] == "up" || f[2] == "down") {
				d.Services = append(d.Services, healthService{Name: f[1], Running: f[2] == "up"})
			}
		}
	}
	for _, t := range temps { // report the hottest sensor
		if d.TemperatureC == nil || t > *d.TemperatureC {
			v := t
			d.TemperatureC = &v
		}
	}
	if d.MemUsedPct >= healthWarnMemPct {
		d.Warnings = append(d.Warnings, "Memory is nearly full")
	}
	if d.Overlay != nil && d.Overlay.UsedPercent >= healthWarnStoragePct {
		d.Warnings = append(d.Warnings, "Flash (overlay) is nearly full")
	}
	if d.Tmp != nil && d.Tmp.UsedPercent >= healthWarnStoragePct {
		d.Warnings = append(d.Warnings, "/tmp is nearly full")
	}
	if d.TemperatureC != nil && *d.TemperatureC >= tempWarnC(d.TemperatureLimitC) {
		d.Warnings = append(d.Warnings, "Temperature is high")
	}
	if len(d.Load) == 3 && d.CPUs > 0 && d.Load[1] >= healthWarnLoadPerCPU*float64(d.CPUs) {
		d.Warnings = append(d.Warnings, "CPU has been busy for minutes")
	}
	for _, s := range d.Services {
		if !s.Running {
			d.Warnings = append(d.Warnings, "Service "+s.Name+" is enabled but not running")
		}
	}
	return d
}

// collectHealthDetail runs the detail operation. A failure (unsupported firmware,
// timeout) returns nil and never marks the device degraded.
func collectHealthDetail(ctx context.Context, session *deviceSession) *healthDetail {
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) < healthDetailMinLeft {
		return nil
	}
	res := session.run(healthDetailOperation)
	if res.Status != "ok" {
		return nil
	}
	d := parseHealthDetail(res.Output)
	if d.MemTotalKB == 0 && d.Overlay == nil && d.Tmp == nil && d.Load == nil {
		return nil
	}
	return &d
}

// storedHealthDetail is the stored health detail and when it was read. It never calls the device.
type storedHealthDetail struct {
	Detail *healthDetail `json:"detail"`
	ReadAt *time.Time    `json:"read_at,omitempty"`
}

func fieldFloat(f map[string]string, k string) *float64 {
	if v, err := strconv.ParseFloat(f[k], 64); err == nil {
		return &v
	}
	return nil
}

func fieldInt64(f map[string]string, k string) int64 {
	v, _ := strconv.ParseInt(f[k], 10, 64)
	return v
}

// healthDetailFromFields is the inverse of healthDetailRecords, for the fields the UI shows.
func healthDetailFromFields(f map[string]string) healthDetail {
	d := healthDetail{
		MemTotalKB: fieldInt64(f, "mem_total_kb"), MemAvailKB: fieldInt64(f, "mem_available_kb"),
		MemUsedPct: int(fieldInt64(f, "mem_used_percent")), CPUs: int(fieldInt64(f, "cpus")),
		TemperatureC: fieldFloat(f, "temperature_c"), TemperatureLimitC: fieldFloat(f, "temperature_limit_c"),
	}
	for _, p := range strings.Fields(f["load"]) {
		if v, err := strconv.ParseFloat(p, 64); err == nil {
			d.Load = append(d.Load, v)
		}
	}
	for name, dst := range map[string]**healthStorage{"overlay": &d.Overlay, "tmp": &d.Tmp} {
		if size := fieldInt64(f, name+"_size_kb"); size > 0 {
			*dst = &healthStorage{SizeKB: size, UsedKB: fieldInt64(f, name+"_used_kb"), UsedPercent: int(fieldInt64(f, name+"_used_percent"))}
		}
	}
	return d
}

// getStoredHealthDetail serves GET /api/devices/{id}/health-detail from the store. No SSH.
func (a *app) getStoredHealthDetail(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_device_status") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	var f map[string]string
	var seen time.Time
	err := a.db.QueryRow(r.Context(), `SELECT fields,last_seen FROM device_records
		WHERE device_id=$1 AND category='device' AND entity=$2 AND key='detail'`, deviceID, entityHealthDetail).Scan(&f, &seen)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusOK, storedHealthDetail{})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the stored health detail")
		return
	}
	d := healthDetailFromFields(f)
	writeJSON(w, http.StatusOK, storedHealthDetail{Detail: &d, ReadAt: &seen})
}

// listTemperatureMaxAge hides a reading too old to show without its time. It is twice the
// longest monitoring interval the settings allow.
const listTemperatureMaxAge = 2 * time.Hour

// withStoredTemperatures returns a copy of the list with temperatures for roles that may read
// the health detail. It copies because the network state snapshot is shared between users. A
// failed read only leaves temperatures out.
func (a *app) withStoredTemperatures(ctx context.Context, role string, devices []device) []device {
	if !canDo(role, "get_device_status") {
		return devices
	}
	out := append(make([]device, 0, len(devices)), devices...)
	if err := a.addStoredTemperatures(ctx, out); err != nil {
		log.Printf("device list: could not read stored temperatures")
	}
	return out
}

// addStoredTemperatures fills the temperature of each reachable device from the store. No SSH.
// A device without a sensor, without a recent read, offline or never checked keeps none.
func (a *app) addStoredTemperatures(ctx context.Context, devices []device) error {
	rows, err := a.db.Query(ctx, `SELECT device_id::text,fields FROM device_records
		WHERE category='device' AND entity=$1 AND key='detail' AND last_seen > $2`,
		entityHealthDetail, time.Now().Add(-listTemperatureMaxAge))
	if err != nil {
		return err
	}
	defer rows.Close()
	byID := map[string]map[string]string{}
	for rows.Next() {
		var id string
		var f map[string]string
		if err := rows.Scan(&id, &f); err != nil {
			return err
		}
		byID[id] = f
	}
	for i := range devices {
		d := &devices[i]
		if f, ok := byID[d.ID]; ok && (d.Status == "online" || d.Status == "degraded") {
			d.TemperatureC, d.TemperatureLimitC = fieldFloat(f, "temperature_c"), fieldFloat(f, "temperature_limit_c")
		}
	}
	return rows.Err()
}
