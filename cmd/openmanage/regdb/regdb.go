// Package regdb reads the binary regulatory.db the Linux kernel loads (net/wireless/reg.c,
// FWDB_VERSION 20) and sets one country's radar region. It never adds a band, never changes a
// rule and never touches a country other than the one asked for: Patch refuses anything it
// cannot prove, and Verify re-parses both files and fails on any other difference.
package regdb

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
)

// Radar regions as the kernel stores them in the collection's dfs_region byte.
const (
	DFSUnset byte = 0
	DFSFCC   byte = 1
	DFSETSI  byte = 2
	DFSJP    byte = 3
)

const (
	magic        = 0x52474442
	version      = 20
	maxFileBytes = 1 << 20
	flagDFS      = 1 << 2
)

// Rule is one frequency rule, in the file's own units (kHz, mBm).
type Rule struct {
	Flags   byte
	MaxEIRP uint16
	Start   uint32
	End     uint32
	MaxBW   uint32
	Tail    string // optional data (CAC timeout, WMM pointer) kept verbatim
}

// Country is one parsed country block.
type Country struct {
	Alpha2 string
	Region byte
	Rules  []Rule
	collAt int // byte offset of the collection
}

// DB is a parsed regulatory.db.
type DB struct {
	Countries map[string]*Country
	order     []string
	slots     map[string]int // alpha2 -> byte offset of its 4-byte country slot
	collUsers map[int][]string
	size      int
}

// RegionName is the word `iw reg get` prints for a region byte.
func RegionName(b byte) string {
	switch b {
	case DFSFCC:
		return "FCC"
	case DFSETSI:
		return "ETSI"
	case DFSJP:
		return "JP"
	case DFSUnset:
		return "UNSET"
	}
	return "unknown"
}

// RegionByte maps ETSI, FCC or JP to the kernel byte. UNSET is not accepted: this package
// only ever sets a region.
func RegionByte(name string) (byte, bool) {
	switch name {
	case "ETSI", "DFS-ETSI":
		return DFSETSI, true
	case "FCC", "DFS-FCC":
		return DFSFCC, true
	case "JP", "DFS-JP":
		return DFSJP, true
	}
	return 0, false
}

var errMalformed = errors.New("regulatory.db is malformed")

// Parse validates and reads a database the way the kernel's valid_regdb does (bounds, magic,
// version) and returns every country with its rules.
func Parse(data []byte) (*DB, error) {
	if len(data) < 8 || len(data) > maxFileBytes {
		return nil, errMalformed
	}
	if binary.BigEndian.Uint32(data[0:4]) != magic || binary.BigEndian.Uint32(data[4:8]) != version {
		return nil, fmt.Errorf("%w: wrong magic or version", errMalformed)
	}
	db := &DB{Countries: map[string]*Country{}, slots: map[string]int{}, collUsers: map[int][]string{}, size: len(data)}
	for off := 8; ; off += 4 {
		if off+4 > len(data) {
			return nil, fmt.Errorf("%w: no country list end", errMalformed)
		}
		ptr := int(binary.BigEndian.Uint16(data[off+2:off+4])) << 2
		if ptr == 0 {
			break
		}
		alpha := string(data[off : off+2])
		if _, dup := db.Countries[alpha]; dup {
			return nil, fmt.Errorf("%w: duplicate country %s", errMalformed, alpha)
		}
		c, err := parseCollection(data, ptr, alpha)
		if err != nil {
			return nil, err
		}
		db.Countries[alpha] = c
		db.order = append(db.order, alpha)
		db.slots[alpha] = off
		db.collUsers[ptr] = append(db.collUsers[ptr], alpha)
	}
	return db, nil
}

func parseCollection(data []byte, ptr int, alpha string) (*Country, error) {
	if ptr+3 > len(data) {
		return nil, fmt.Errorf("%w: %s collection out of range", errMalformed, alpha)
	}
	clen, n := int(data[ptr]), int(data[ptr+1])
	if clen < 3 {
		return nil, fmt.Errorf("%w: %s collection too short", errMalformed, alpha)
	}
	rp := ptr + (clen+1)&^1
	if rp+2*n > len(data) {
		return nil, fmt.Errorf("%w: %s rule list out of range", errMalformed, alpha)
	}
	c := &Country{Alpha2: alpha, Region: data[ptr+2], collAt: ptr}
	for i := 0; i < n; i++ {
		r := int(binary.BigEndian.Uint16(data[rp+2*i:])) << 2
		if r+16 > len(data) {
			return nil, fmt.Errorf("%w: %s rule out of range", errMalformed, alpha)
		}
		rl := int(data[r])
		if rl < 16 || r+rl > len(data) {
			return nil, fmt.Errorf("%w: %s rule length", errMalformed, alpha)
		}
		c.Rules = append(c.Rules, Rule{
			Flags: data[r+1], MaxEIRP: binary.BigEndian.Uint16(data[r+2:]),
			Start: binary.BigEndian.Uint32(data[r+4:]), End: binary.BigEndian.Uint32(data[r+8:]),
			MaxBW: binary.BigEndian.Uint32(data[r+12:]), Tail: string(data[r+16 : r+rl]),
		})
	}
	return c, nil
}

// HasDFSRules reports whether the country already carries DFS-flagged rules inside the 5 GHz
// radar bands (5250-5350 and 5470-5725 MHz). A region is only ever set where the database
// already says the band needs radar checking; this package never creates that need.
func (c *Country) HasDFSRules() bool {
	for _, r := range c.Rules {
		if r.Flags&flagDFS != 0 && r.Start >= 5250000 && r.End <= 5725000 {
			return true
		}
	}
	return false
}

// Patch returns a copy of data in which only country alpha2's radar region is region. It
// refuses unless the country exists, currently has region UNSET, already has DFS-flagged 5 GHz
// rules, and the result re-parses to the same database apart from that one region byte. When
// the country shares its rule block with another country, the block is copied to the end of
// the file for this country alone, so no other country changes.
func Patch(data []byte, alpha2 string, region byte) ([]byte, error) {
	if region != DFSETSI && region != DFSFCC && region != DFSJP {
		return nil, errors.New("region must be ETSI, FCC or JP")
	}
	db, err := Parse(data)
	if err != nil {
		return nil, err
	}
	c, ok := db.Countries[alpha2]
	if !ok {
		return nil, fmt.Errorf("country %s is not in this database", alpha2)
	}
	if c.Region != DFSUnset {
		return nil, fmt.Errorf("country %s already has radar region %s", alpha2, RegionName(c.Region))
	}
	if !c.HasDFSRules() {
		return nil, fmt.Errorf("country %s has no DFS-flagged 5 GHz rules in this database", alpha2)
	}
	out := append([]byte(nil), data...)
	if users := db.collUsers[c.collAt]; len(users) == 1 {
		out[c.collAt+2] = region
	} else {
		clen, n := int(data[c.collAt]), int(data[c.collAt+1])
		blockLen := ((clen + 1) &^ 1) + 2*n
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
		newAt := len(out)
		out = append(out, data[c.collAt:c.collAt+blockLen]...)
		out[newAt+2] = region
		if newAt>>2 > 0xFFFF {
			return nil, errors.New("database too large to extend")
		}
		binary.BigEndian.PutUint16(out[db.slots[alpha2]+2:], uint16(newAt>>2))
	}
	if err := Verify(data, out, alpha2, region); err != nil {
		return nil, err
	}
	return out, nil
}

// Verify re-parses both files and fails unless they are the same database except for one
// country's region byte, which must be oldBytes UNSET and the given region in the new file.
func Verify(before, after []byte, alpha2 string, region byte) error {
	a, err := Parse(before)
	if err != nil {
		return err
	}
	b, err := Parse(after)
	if err != nil {
		return err
	}
	if len(a.Countries) != len(b.Countries) {
		return errors.New("country count changed")
	}
	names := make([]string, 0, len(a.Countries))
	for k := range a.Countries {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		x, y := a.Countries[k], b.Countries[k]
		if y == nil {
			return fmt.Errorf("country %s disappeared", k)
		}
		if len(x.Rules) != len(y.Rules) {
			return fmt.Errorf("rules of %s changed", k)
		}
		for i := range x.Rules {
			if x.Rules[i] != y.Rules[i] {
				return fmt.Errorf("rule %d of %s changed", i, k)
			}
		}
		want := x.Region
		if k == alpha2 {
			want = region
		}
		if y.Region != want {
			return fmt.Errorf("region of %s is %s, expected %s", k, RegionName(y.Region), RegionName(want))
		}
	}
	if !bytes.Equal(before[:8], after[:8]) {
		return errors.New("header changed")
	}
	return nil
}

// Region returns the region word for a country in a database, or "" when it is absent.
func Region(data []byte, alpha2 string) string {
	db, err := Parse(data)
	if err != nil {
		return ""
	}
	if c, ok := db.Countries[alpha2]; ok {
		return RegionName(c.Region)
	}
	return ""
}
