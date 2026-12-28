package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
)

type asnRow struct {
	start, end uint64
	name       string
}

// encodeASN builds asn_data.bin.gz (format in cmd/openmanage/asn.go) from the DB-IP IP to ASN
// Lite CSV: start,end,asn,organisation. IPv6 ranges are kept at /64 precision.
func encodeASN(csvGz []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(csvGz))
	if err != nil {
		return nil, err
	}
	cr := csv.NewReader(zr)
	cr.FieldsPerRecord = -1
	var v4, v6 []asnRow
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(rec) < 4 || rec[3] == "" {
			continue
		}
		start, e1 := netip.ParseAddr(rec[0])
		end, e2 := netip.ParseAddr(rec[1])
		if e1 != nil || e2 != nil || start.Is4() != end.Is4() {
			continue
		}
		if start.Is4() {
			s, e := start.As4(), end.As4()
			v4 = append(v4, asnRow{uint64(binary.BigEndian.Uint32(s[:])), uint64(binary.BigEndian.Uint32(e[:])), rec[3]})
		} else {
			s, e := start.As16(), end.As16()
			v6 = append(v6, asnRow{binary.BigEndian.Uint64(s[:8]), binary.BigEndian.Uint64(e[:8]), rec[3]})
		}
	}
	if len(v4) == 0 {
		return nil, errors.New("db-ip ASN CSV has no IPv4 ranges")
	}
	index := map[string]uint64{}
	var names []string
	var body []byte
	for _, rows := range [][]asnRow{v4, v6} {
		slices.SortFunc(rows, func(a, b asnRow) int {
			if a.start < b.start {
				return -1
			}
			if a.start > b.start {
				return 1
			}
			return 0
		})
		var kept []asnRow
		var next uint64
		for _, r := range rows {
			// Ranges narrower than the stored precision can collide: keep the first.
			if len(kept) > 0 && r.start < next {
				r.start = next
			}
			if r.end < r.start {
				continue
			}
			if n := len(kept); n > 0 && kept[n-1].name == r.name && kept[n-1].end+1 == r.start {
				kept[n-1].end = r.end
			} else {
				kept = append(kept, r)
			}
			next = r.end + 1
		}
		body = binary.AppendUvarint(body, uint64(len(kept)))
		next = 0
		for _, r := range kept {
			i, ok := index[r.name]
			if !ok {
				i = uint64(len(names))
				index[r.name] = i
				names = append(names, r.name)
			}
			body = binary.AppendUvarint(body, r.start-next)
			body = binary.AppendUvarint(body, r.end-r.start)
			body = binary.AppendUvarint(body, i)
			next = r.end + 1
		}
	}
	data := binary.AppendUvarint([]byte("OMASN1"), uint64(len(names)))
	for _, n := range names {
		data = binary.AppendUvarint(data, uint64(len(n)))
		data = append(data, n...)
	}
	data = append(data, body...)
	var out bytes.Buffer
	zw, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(data); err != nil {
		return nil, fmt.Errorf("compress: %w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
