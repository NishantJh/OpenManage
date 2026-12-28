package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
)

// Offline IPv4 country geolocation from the DB-IP IP to Country Lite database.
// Source: https://db-ip.com/db/download/ip-to-country-lite
// License: Creative Commons Attribution 4.0 International (CC BY 4.0).
// Attribution: "IP Geolocation by DB-IP" with a link to https://db-ip.com.
//
// The embedded file is a compact binary table generated from the DB-IP CSV:
//
//	magic "OMGEO3"
//	uint16 source length, source bytes (the DB-IP month, for example "2026-12")
//	uint16 country count
//	per country: 2-byte ISO code, uint16 name length, name, float32 lat, float32 lon
//	uint32 range count
//	per range: uvarint gap from the previous end+1, uvarint length, uint8 country index
//
// Older OMGEO2 files without the source label still load. Only IPv4 ranges are included
// in this first version. IPv6 destinations are left without a country and are not
// blocked by the country block feature.
//
//go:generate go run ../geoipgen -out geoip_data.bin.gz -asn-out asn_data.bin.gz
//go:embed geoip_data.bin.gz
var geoData []byte

type geoCountryInfo struct {
	Code string  `json:"code"`
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

type geoRange struct {
	Start uint32
	End   uint32
	CC    string
}

var (
	geoCountries     = map[string]geoCountryInfo{}
	geoCountryOrder  []string
	geoRanges        []geoRange
	geoRangesByCC    = map[string][]geoRange{}
	geoCIDRCache     = map[string][]string{}
	geoCIDRCacheLock sync.Mutex
	// geoDataSource is the DB-IP month the embedded data came from, for example "2026-12".
	geoDataSource string
)

func init() {
	if err := loadGeoData(); err != nil {
		panic("geoip: " + err.Error())
	}
}

func loadGeoData() error {
	zr, err := gzip.NewReader(bytes.NewReader(geoData))
	if err != nil {
		return fmt.Errorf("embedded database is not gzip: %w", err)
	}
	defer zr.Close()
	r := bufio.NewReader(zr)
	magic := make([]byte, 6)
	if _, err := io.ReadFull(r, magic); err != nil {
		return fmt.Errorf("could not read header: %w", err)
	}
	switch string(magic) {
	case "OMGEO2":
		// Older files have no source label.
	case "OMGEO3":
		var sourceLen uint16
		if err := binary.Read(r, binary.BigEndian, &sourceLen); err != nil {
			return fmt.Errorf("could not read source length: %w", err)
		}
		source := make([]byte, sourceLen)
		if _, err := io.ReadFull(r, source); err != nil {
			return fmt.Errorf("could not read source: %w", err)
		}
		geoDataSource = string(source)
	default:
		return errors.New("embedded database has an unknown format")
	}
	var countryCount uint16
	if err := binary.Read(r, binary.BigEndian, &countryCount); err != nil {
		return fmt.Errorf("could not read country count: %w", err)
	}
	codes := make([]string, 0, countryCount)
	for i := 0; i < int(countryCount); i++ {
		code := make([]byte, 2)
		if _, err := io.ReadFull(r, code); err != nil {
			return fmt.Errorf("could not read country code: %w", err)
		}
		var nameLen uint16
		if err := binary.Read(r, binary.BigEndian, &nameLen); err != nil {
			return fmt.Errorf("could not read country name length: %w", err)
		}
		name := make([]byte, nameLen)
		if _, err := io.ReadFull(r, name); err != nil {
			return fmt.Errorf("could not read country name: %w", err)
		}
		var latBits, lonBits uint32
		if err := binary.Read(r, binary.BigEndian, &latBits); err != nil {
			return fmt.Errorf("could not read country latitude: %w", err)
		}
		if err := binary.Read(r, binary.BigEndian, &lonBits); err != nil {
			return fmt.Errorf("could not read country longitude: %w", err)
		}
		cc := strings.ToUpper(string(code))
		geoCountries[cc] = geoCountryInfo{
			Code: cc,
			Name: string(name),
			Lat:  float64(math.Float32frombits(latBits)),
			Lon:  float64(math.Float32frombits(lonBits)),
		}
		codes = append(codes, cc)
	}
	geoCountryOrder = codes
	var rangeCount uint32
	if err := binary.Read(r, binary.BigEndian, &rangeCount); err != nil {
		return fmt.Errorf("could not read range count: %w", err)
	}
	geoRanges = make([]geoRange, 0, rangeCount)
	var prevEnd uint64
	for i := uint32(0); i < rangeCount; i++ {
		gap, err := binary.ReadUvarint(r)
		if err != nil {
			return fmt.Errorf("could not read range gap: %w", err)
		}
		length, err := binary.ReadUvarint(r)
		if err != nil {
			return fmt.Errorf("could not read range length: %w", err)
		}
		idx, err := r.ReadByte()
		if err != nil {
			return fmt.Errorf("could not read range country: %w", err)
		}
		if int(idx) >= len(codes) {
			return errors.New("range country index is out of bounds")
		}
		start := prevEnd + gap
		end := start + length
		if start > math.MaxUint32 || end > math.MaxUint32 {
			return errors.New("range is outside IPv4")
		}
		cc := codes[idx]
		geoRanges = append(geoRanges, geoRange{Start: uint32(start), End: uint32(end), CC: cc})
		geoRangesByCC[cc] = append(geoRangesByCC[cc], geoRange{Start: uint32(start), End: uint32(end), CC: cc})
		prevEnd = end + 1
	}
	return nil
}

// geoLookup returns the country for a public IPv4 address. Private, loopback, link-local,
// multicast and unknown addresses return ok=false.
func geoLookup(raw string) (geoCountryInfo, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || !addr.Is4() {
		return geoCountryInfo{}, false
	}
	if addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsUnspecified() {
		return geoCountryInfo{}, false
	}
	ip := addr.As4()
	v := binary.BigEndian.Uint32(ip[:])
	// Find the last range whose start is <= v.
	i := sort.Search(len(geoRanges), func(i int) bool { return geoRanges[i].Start > v }) - 1
	if i < 0 || v > geoRanges[i].End {
		return geoCountryInfo{}, false
	}
	cc := geoRanges[i].CC
	if cc == "" || cc == "ZZ" {
		return geoCountryInfo{}, false
	}
	info, ok := geoCountries[cc]
	if !ok {
		info = geoCountryInfo{Code: cc, Name: cc}
	}
	return info, true
}

// geoCountryList returns every country in the database, sorted by name.
func geoCountryList() []geoCountryInfo {
	out := make([]geoCountryInfo, 0, len(geoCountries))
	for _, cc := range geoCountryOrder {
		if cc == "ZZ" {
			continue
		}
		out = append(out, geoCountries[cc])
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Code < out[j].Code
	})
	return out
}

// geoCountryCIDRs returns the IPv4 CIDR blocks for a country, or an error when the country
// is unknown or has no ranges. The result is cached in memory.
func geoCountryCIDRs(code string) ([]string, error) {
	cc := strings.ToUpper(strings.TrimSpace(code))
	if cc == "" || cc == "ZZ" {
		return nil, errors.New("choose a country")
	}
	if _, ok := geoCountries[cc]; !ok {
		return nil, errors.New("unknown country code")
	}
	geoCIDRCacheLock.Lock()
	defer geoCIDRCacheLock.Unlock()
	if cached, ok := geoCIDRCache[cc]; ok {
		if len(cached) == 0 {
			return nil, errors.New("this country has no IPv4 ranges in the GeoIP database")
		}
		return cached, nil
	}
	ranges := geoRangesByCC[cc]
	out := make([]string, 0, len(ranges))
	for _, r := range ranges {
		out = append(out, rangeToCIDRs(r.Start, r.End)...)
	}
	geoCIDRCache[cc] = out
	if len(out) == 0 {
		return nil, errors.New("this country has no IPv4 ranges in the GeoIP database")
	}
	return out, nil
}

// rangeToCIDRs converts an inclusive IPv4 range to the smallest list of CIDR blocks.
func rangeToCIDRs(start, end uint32) []string {
	var out []string
	cur := uint64(start)
	last := uint64(end)
	for cur <= last {
		var align uint64
		if cur == 0 {
			align = 1 << 32
		} else {
			align = cur & -cur
		}
		remaining := last - cur + 1
		size := align
		for size > remaining {
			size >>= 1
		}
		prefix := 32 - trailingZeros64(size)
		ip := make(net.IP, 4)
		binary.BigEndian.PutUint32(ip, uint32(cur))
		out = append(out, fmt.Sprintf("%s/%d", ip.String(), prefix))
		cur += size
	}
	return out
}

func trailingZeros64(v uint64) int {
	if v == 0 {
		return 64
	}
	n := 0
	for v&1 == 0 {
		v >>= 1
		n++
	}
	return n
}
