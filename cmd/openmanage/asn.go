package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"errors"
	"io"
	"net/netip"
	"sort"
	"strings"
	"sync"
)

// Offline address-owner table from the DB-IP IP to ASN Lite database.
// Source: https://db-ip.com/db/download/ip-to-asn-lite, CC BY 4.0.
// Format (gzip): magic "OMASN1", uvarint name count, per name uvarint length + bytes, then for
// IPv4 and IPv6 (upper 64 bits): uvarint range count, per range uvarint gap from the previous
// end+1, uvarint length, uvarint name index.
//
//go:embed asn_data.bin.gz
var asnData []byte

type asnRange struct {
	start, end uint64
	name       uint32
}

type asnTable struct {
	names  []string
	v4, v6 []asnRange
}

// The table is read on first use, so a server that never shows destinations does not pay for it.
var loadedASN = sync.OnceValue(func() asnTable {
	t, _ := parseASNData(asnData)
	return t
})

func parseASNData(raw []byte) (asnTable, error) {
	var t asnTable
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return t, err
	}
	data, err := io.ReadAll(io.LimitReader(zr, 64<<20))
	if err != nil {
		return t, err
	}
	bad := errors.New("asn database is damaged")
	rest, ok := bytes.CutPrefix(data, []byte("OMASN1"))
	if !ok {
		return t, bad
	}
	r := bytes.NewReader(rest)
	n, err := binary.ReadUvarint(r)
	if err != nil || n > 1<<20 {
		return t, bad
	}
	for range n {
		l, err := binary.ReadUvarint(r)
		if err != nil || l > 1024 {
			return t, bad
		}
		name := make([]byte, l)
		if _, err := io.ReadFull(r, name); err != nil {
			return t, bad
		}
		t.names = append(t.names, string(name))
	}
	for _, dst := range []*[]asnRange{&t.v4, &t.v6} {
		count, err := binary.ReadUvarint(r)
		if err != nil || count > 1<<22 {
			return asnTable{}, bad
		}
		var next uint64
		for range count {
			gap, e1 := binary.ReadUvarint(r)
			length, e2 := binary.ReadUvarint(r)
			name, e3 := binary.ReadUvarint(r)
			if e1 != nil || e2 != nil || e3 != nil || name >= uint64(len(t.names)) {
				return asnTable{}, bad
			}
			start := next + gap
			*dst = append(*dst, asnRange{start, start + length, uint32(name)})
			next = start + length + 1
		}
	}
	return t, nil
}

func (t asnTable) lookup(raw string) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return ""
	}
	ranges, b := t.v6, addr.As16()
	v := binary.BigEndian.Uint64(b[:8])
	if addr.Is4() {
		b4 := addr.As4()
		ranges, v = t.v4, uint64(binary.BigEndian.Uint32(b4[:]))
	}
	i := sort.Search(len(ranges), func(i int) bool { return ranges[i].start > v }) - 1
	if i < 0 || v > ranges[i].end {
		return ""
	}
	return t.names[ranges[i].name]
}

// asnLookup returns the registry organisation that owns a public address, or "".
func asnLookup(ip string) string { return loadedASN().lookup(ip) }
