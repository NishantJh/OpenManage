// Command geoipgen builds cmd/openmanage/geoip_data.bin.gz from the DB-IP IP to Country
// Lite database and Natural Earth country metadata.
//
// Source: https://db-ip.com/db/download/ip-to-country-lite
// License: Creative Commons Attribution 4.0 International (CC BY 4.0).
// Attribution: "IP Geolocation by DB-IP" with a link to https://db-ip.com.
//
// Run from the repository root:
//
//	go run ./cmd/geoipgen -out cmd/openmanage/geoip_data.bin.gz
//
// Or from cmd/openmanage:
//
//	go generate ./cmd/openmanage
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	defaultOut = "cmd/openmanage/geoip_data.bin.gz"
	// dbipBaseURL is the free DB-IP Lite download directory. Files are named
	// dbip-country-lite-YYYY-MM.csv.gz and are published monthly.
	dbipBaseURL = "https://download.db-ip.com/free"
	// naturalEarthURL is pinned to a release so a rebuild uses the same country metadata.
	// The 50m file includes small countries such as Singapore that the 110m file omits.
	naturalEarthURL = "https://raw.githubusercontent.com/nvkelso/natural-earth-vector/v5.1.2/geojson/ne_50m_admin_0_countries.geojson"
	maxDownload     = 64 << 20
)

type featureCollection struct {
	Features []struct {
		Properties map[string]any `json:"properties"`
		Geometry   struct {
			Type        string          `json:"type"`
			Coordinates json.RawMessage `json:"coordinates"`
		} `json:"geometry"`
	} `json:"features"`
}

type countryMeta struct {
	Code  string
	Name  string
	Lat   float64
	Lon   float64
	score int
}

type v4range struct {
	Start uint32
	End   uint32
	CC    string
}

func main() {
	out := flag.String("out", defaultOut, "output file")
	month := flag.String("month", "", "DB-IP month as YYYY-MM (default: current UTC month, then previous month)")
	csvPath := flag.String("csv", "", "local DB-IP country lite CSV.gz instead of downloading")
	geoPath := flag.String("countries", "", "local Natural Earth countries GeoJSON instead of downloading")
	baseURL := flag.String("base-url", dbipBaseURL, "DB-IP download base URL")
	geoURL := flag.String("natural-earth-url", naturalEarthURL, "Natural Earth countries GeoJSON URL")
	timeout := flag.Duration("timeout", 2*time.Minute, "HTTP timeout")
	asnOut := flag.String("asn-out", "", "also write the address-owner table to this file")
	asnCSV := flag.String("asn-csv", "", "local DB-IP ASN lite CSV.gz instead of downloading")
	flag.Parse()

	if err := run(*out, *month, *csvPath, *geoPath, *baseURL, *geoURL, *timeout); err != nil {
		fmt.Fprintln(os.Stderr, "geoipgen:", err)
		os.Exit(1)
	}
	if *asnOut == "" {
		return
	}
	if err := runASN(*asnOut, *month, *asnCSV, *baseURL, *timeout); err != nil {
		fmt.Fprintln(os.Stderr, "geoipgen:", err)
		os.Exit(1)
	}
}

func runASN(out, month, csvPath, baseURL string, timeout time.Duration) error {
	var raw []byte
	var err error
	if csvPath != "" {
		raw, err = os.ReadFile(csvPath) // #nosec G304 -- local generator input path chosen by the operator.
	} else {
		raw, _, err = downloadDBIP(&http.Client{Timeout: timeout}, baseURL, "asn", month)
	}
	if err != nil {
		return err
	}
	data, err := encodeASN(raw)
	if err != nil {
		return err
	}
	fmt.Printf("asn bytes=%d out=%s\n", len(data), out)
	return writeAtomic(out, data)
}

func run(out, month, csvPath, geoPath, baseURL, geoURL string, timeout time.Duration) error {
	client := &http.Client{Timeout: timeout}
	geoBytes, err := readSource(client, geoPath, geoURL)
	if err != nil {
		return fmt.Errorf("natural Earth countries: %w", err)
	}
	countries, err := parseCountries(geoBytes)
	if err != nil {
		return fmt.Errorf("natural Earth countries: %w", err)
	}

	var csvBytes []byte
	source := month
	if csvPath != "" {
		csvBytes, err = os.ReadFile(csvPath) // #nosec G304 -- local generator input path chosen by the operator.
		if err != nil {
			return fmt.Errorf("read CSV: %w", err)
		}
		if source == "" {
			source = monthFromName(filepath.Base(csvPath))
		}
	} else {
		csvBytes, source, err = downloadDBIP(client, baseURL, "country", month)
		if err != nil {
			return err
		}
	}
	if source == "" {
		source = "unknown"
	}
	ranges, err := parseRanges(csvBytes)
	if err != nil {
		return fmt.Errorf("db-ip CSV: %w", err)
	}
	if len(ranges) == 0 {
		return errors.New("db-ip CSV has no IPv4 ranges")
	}
	if len(countries) == 0 {
		return errors.New("natural Earth has no countries")
	}
	countries, missing := ensureCountries(countries, ranges)
	if len(missing) > 0 {
		fmt.Fprintf(os.Stderr, "geoipgen: warning: no Natural Earth metadata for %s; using the code as the name\n", strings.Join(missing, ", "))
	}

	data, err := encode(countries, ranges, source)
	if err != nil {
		return err
	}
	if err := writeAtomic(out, data); err != nil {
		return err
	}
	fmt.Printf("source=%s countries=%d ranges=%d bytes=%d out=%s\n", source, len(countries), len(ranges), len(data), out)
	return nil
}

func readSource(client *http.Client, local, url string) ([]byte, error) {
	if local != "" {
		return os.ReadFile(local) // #nosec G304 -- local generator input path chosen by the operator.
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "OpenManage-geoipgen/1.0 (+https://github.com/NishantJh/OpenManage)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
}

func downloadDBIP(client *http.Client, baseURL, kind, month string) ([]byte, string, error) {
	months := []string{}
	if month != "" {
		if !validMonth(month) {
			return nil, "", fmt.Errorf("month %q must be YYYY-MM", month)
		}
		months = append(months, month)
	} else {
		now := time.Now().UTC()
		months = append(months, now.Format("2006-01"), now.AddDate(0, -1, 0).Format("2006-01"))
	}
	var lastErr error
	for _, m := range months {
		url := strings.TrimRight(baseURL, "/") + "/dbip-" + kind + "-lite-" + m + ".csv.gz"
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("User-Agent", "OpenManage-geoipgen/1.0 (+https://github.com/NishantJh/OpenManage)")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			lastErr = fmt.Errorf("GET %s: %s", url, resp.Status)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, "", fmt.Errorf("GET %s: %s", url, resp.Status)
		}
		if readErr != nil {
			return nil, "", readErr
		}
		if len(body) > maxDownload {
			return nil, "", fmt.Errorf("GET %s: file is larger than %d bytes", url, maxDownload)
		}
		return body, m, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no DB-IP month available")
	}
	return nil, "", lastErr
}

func validMonth(s string) bool {
	if len(s) != 7 || s[4] != '-' {
		return false
	}
	for i, c := range s {
		if i == 4 {
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
	}
	m := int(s[5]-'0')*10 + int(s[6]-'0')
	return m >= 1 && m <= 12
}

func monthFromName(name string) string {
	// dbip-country-lite-2026-12.csv.gz
	parts := strings.Split(name, "-")
	for i := 0; i+1 < len(parts); i++ {
		if len(parts[i]) == 4 && len(parts[i+1]) >= 2 {
			candidate := parts[i] + "-" + parts[i+1][:2]
			if validMonth(candidate) {
				return candidate
			}
		}
	}
	return ""
}

func parseCountries(raw []byte) ([]countryMeta, error) {
	var fc featureCollection
	if err := json.Unmarshal(raw, &fc); err != nil {
		return nil, err
	}
	byCode := map[string]countryMeta{}
	for _, f := range fc.Features {
		// Prefer ISO_A2. ISO_A2_EH also carries the sovereign code on dependencies
		// (for example Ashmore and Cartier Is. has ISO_A2_EH=AU), which would
		// otherwise overwrite the country itself.
		code := str(f.Properties["ISO_A2"])
		if !validCountryCode(code) {
			code = str(f.Properties["ISO_A2_EH"])
		}
		if !validCountryCode(code) {
			continue
		}
		name := str(f.Properties["NAME"])
		if name == "" {
			name = str(f.Properties["ADMIN"])
		}
		lat, lon := centroid(f.Geometry.Type, f.Geometry.Coordinates)
		code = strings.ToUpper(code)
		score := countryScore(f.Properties)
		if existing, ok := byCode[code]; ok && existing.score >= score {
			continue
		}
		byCode[code] = countryMeta{Code: code, Name: name, Lat: lat, Lon: lon, score: score}
	}
	for k, v := range map[string]countryMeta{
		"BQ": {Code: "BQ", Name: "Caribbean Netherlands", Lat: 12.2, Lon: -68.3},
		"BV": {Code: "BV", Name: "Bouvet Island", Lat: -54.4, Lon: 3.4},
		"CC": {Code: "CC", Name: "Cocos (Keeling) Islands", Lat: -12.2, Lon: 96.9},
		"GF": {Code: "GF", Name: "French Guiana", Lat: 4.0, Lon: -53.0},
		"GI": {Code: "GI", Name: "Gibraltar", Lat: 36.1, Lon: -5.35},
		"GP": {Code: "GP", Name: "Guadeloupe", Lat: 16.25, Lon: -61.55},
		"MQ": {Code: "MQ", Name: "Martinique", Lat: 14.65, Lon: -61.0},
		"RE": {Code: "RE", Name: "Réunion", Lat: -21.1, Lon: 55.5},
		"SJ": {Code: "SJ", Name: "Svalbard and Jan Mayen", Lat: 78.0, Lon: 20.0},
		"TK": {Code: "TK", Name: "Tokelau", Lat: -9.2, Lon: -171.8},
		"UM": {Code: "UM", Name: "United States Minor Outlying Islands", Lat: 19.3, Lon: 166.6},
		"XK": {Code: "XK", Name: "Kosovo", Lat: 42.6, Lon: 20.9},
		"YT": {Code: "YT", Name: "Mayotte", Lat: -12.8, Lon: 45.2},
		"ZZ": {Code: "ZZ", Name: "Unknown", Lat: 0, Lon: 0},
	} {
		if _, ok := byCode[k]; !ok {
			byCode[k] = v
		}
	}
	out := make([]countryMeta, 0, len(byCode))
	for _, c := range byCode {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, nil
}

func validCountryCode(code string) bool {
	if len(code) != 2 {
		return false
	}
	for i := 0; i < 2; i++ {
		if code[i] < 'A' || code[i] > 'Z' {
			return false
		}
	}
	return true
}

func countryScore(props map[string]any) int {
	switch str(props["TYPE"]) {
	case "Country", "Sovereign country":
		return 3
	case "Dependency", "Lease", "Geo unit":
		return 1
	default:
		return 2
	}
}

func parseRanges(raw []byte) ([]v4range, error) {
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	sc := bufio.NewScanner(zr)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var ranges []v4range
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 3 {
			continue
		}
		start, err1 := netip.ParseAddr(strings.TrimSpace(parts[0]))
		end, err2 := netip.ParseAddr(strings.TrimSpace(parts[1]))
		cc := strings.ToUpper(strings.TrimSpace(parts[2]))
		if err1 != nil || err2 != nil || cc == "" || !start.Is4() || !end.Is4() {
			continue
		}
		s4, e4 := start.As4(), end.As4()
		s, e := binary.BigEndian.Uint32(s4[:]), binary.BigEndian.Uint32(e4[:])
		if s > e {
			continue
		}
		ranges = append(ranges, v4range{Start: s, End: e, CC: cc})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].Start < ranges[j].Start })
	// Merge adjacent ranges with the same country. The DB-IP file is sorted and
	// non-overlapping, so this only removes boundaries that carry no information.
	merged := make([]v4range, 0, len(ranges))
	for _, r := range ranges {
		if len(merged) > 0 {
			last := &merged[len(merged)-1]
			if last.CC == r.CC && uint64(last.End)+1 == uint64(r.Start) {
				last.End = r.End
				continue
			}
		}
		merged = append(merged, r)
	}
	return merged, nil
}

// ensureCountries adds a fallback entry for any country code in the ranges that the
// metadata source does not know, so a new DB-IP code never maps to the wrong country.
func ensureCountries(countries []countryMeta, ranges []v4range) ([]countryMeta, []string) {
	known := make(map[string]bool, len(countries))
	for _, c := range countries {
		known[c.Code] = true
	}
	missingSet := map[string]bool{}
	for _, r := range ranges {
		if !known[r.CC] && !missingSet[r.CC] {
			missingSet[r.CC] = true
			countries = append(countries, countryMeta{Code: r.CC, Name: r.CC})
		}
	}
	sort.Slice(countries, func(i, j int) bool { return countries[i].Code < countries[j].Code })
	missing := make([]string, 0, len(missingSet))
	for cc := range missingSet {
		missing = append(missing, cc)
	}
	sort.Strings(missing)
	return countries, missing
}

func encode(countries []countryMeta, ranges []v4range, source string) ([]byte, error) {
	idx := make(map[string]uint8, len(countries))
	for i, c := range countries {
		if len(c.Code) != 2 || i > math.MaxUint8 {
			return nil, fmt.Errorf("invalid country table at %q", c.Code)
		}
		idx[c.Code] = uint8(i)
	}
	var buf bytes.Buffer
	buf.WriteString("OMGEO3")
	if len(source) > math.MaxUint16 {
		return nil, errors.New("source label is too long")
	}
	binary.Write(&buf, binary.BigEndian, uint16(len(source)))
	buf.WriteString(source)
	binary.Write(&buf, binary.BigEndian, uint16(len(countries)))
	for _, c := range countries {
		buf.WriteString(c.Code)
		if len(c.Name) > math.MaxUint16 {
			return nil, fmt.Errorf("country name is too long: %q", c.Name)
		}
		binary.Write(&buf, binary.BigEndian, uint16(len(c.Name)))
		buf.WriteString(c.Name)
		binary.Write(&buf, binary.BigEndian, math.Float32bits(float32(c.Lat)))
		binary.Write(&buf, binary.BigEndian, math.Float32bits(float32(c.Lon)))
	}
	binary.Write(&buf, binary.BigEndian, uint32(len(ranges)))
	var prevEnd uint64
	var tmp [binary.MaxVarintLen64]byte
	for _, r := range ranges {
		ci, ok := idx[r.CC]
		if !ok {
			return nil, fmt.Errorf("range country %q is not in the country table", r.CC)
		}
		if uint64(r.Start) < prevEnd {
			return nil, fmt.Errorf("ranges overlap at %d", r.Start)
		}
		gap := uint64(r.Start) - prevEnd
		n := binary.PutUvarint(tmp[:], gap)
		buf.Write(tmp[:n])
		length := uint64(r.End) - uint64(r.Start)
		n = binary.PutUvarint(tmp[:], length)
		buf.Write(tmp[:n])
		buf.WriteByte(ci)
		prevEnd = uint64(r.End) + 1
	}
	var out bytes.Buffer
	zw, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(buf.Bytes()); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil { // nosemgrep: rules.go.lang.correctness.permissions.incorrect-default-permission -- output directory needs owner execute to write the file
		return err
	}
	tmp, err := os.CreateTemp(dir, ".geoip-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func centroid(typ string, raw json.RawMessage) (float64, float64) {
	var coords any
	if err := json.Unmarshal(raw, &coords); err != nil {
		return 0, 0
	}
	var bestArea, bestLat, bestLon float64
	var walk func(any)
	walk = func(v any) {
		arr, ok := v.([]any)
		if !ok || len(arr) == 0 {
			return
		}
		// A ring is an array of points: [[lon, lat], ...]. A polygon is an array of
		// rings and a multipolygon is an array of polygons, so only treat the array
		// as a ring when its first element is a point with numeric coordinates.
		if first, ok := arr[0].([]any); ok && len(first) >= 2 {
			if _, isNum := first[0].(float64); isNum {
				ring := make([][2]float64, 0, len(arr))
				for _, p := range arr {
					pair, ok := p.([]any)
					if !ok || len(pair) < 2 {
						continue
					}
					lon, _ := pair[0].(float64)
					lat, _ := pair[1].(float64)
					ring = append(ring, [2]float64{lon, lat})
				}
				if len(ring) >= 3 {
					area, lat, lon := ringCentroid(ring)
					if math.Abs(area) > math.Abs(bestArea) {
						bestArea, bestLat, bestLon = area, lat, lon
					}
				}
				return
			}
		}
		for _, child := range arr {
			walk(child)
		}
	}
	walk(coords)
	return bestLat, bestLon
}

func ringCentroid(ring [][2]float64) (area, lat, lon float64) {
	var a, cx, cy float64
	for i := 0; i < len(ring); i++ {
		j := (i + 1) % len(ring)
		x0, y0 := ring[i][0], ring[i][1]
		x1, y1 := ring[j][0], ring[j][1]
		cross := x0*y1 - x1*y0
		a += cross
		cx += (x0 + x1) * cross
		cy += (y0 + y1) * cross
	}
	a *= 0.5
	if math.Abs(a) < 1e-12 {
		return 0, 0, 0
	}
	return a, cy / (6 * a), cx / (6 * a)
}
