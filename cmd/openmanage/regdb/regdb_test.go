package regdb

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"
)

type tc struct {
	alpha  string
	region byte
	rules  [][3]uint32 // start, end, flags
	share  int         // -1 = own block, else index of the country whose block it shares
}

// build writes a small database in the kernel layout: header, country slots, a zero slot,
// then collections and rules, all 4-byte aligned.
func build(cs []tc) []byte {
	var rules, colls bytes.Buffer
	_ = rules
	nslots := len(cs) + 1
	base := 8 + 4*nslots
	// rules area first
	ruleOff := map[[3]uint32]int{}
	var rbuf bytes.Buffer
	for _, c := range cs {
		for _, r := range c.rules {
			if _, ok := ruleOff[r]; ok {
				continue
			}
			ruleOff[r] = base + rbuf.Len()
			b := make([]byte, 16)
			b[0], b[1] = 16, byte(r[2])
			binary.BigEndian.PutUint16(b[2:], 2400)
			binary.BigEndian.PutUint32(b[4:], r[0])
			binary.BigEndian.PutUint32(b[8:], r[1])
			binary.BigEndian.PutUint32(b[12:], 80000)
			rbuf.Write(b)
		}
	}
	collOff := make([]int, len(cs))
	cbase := base + rbuf.Len()
	for i, c := range cs {
		if c.share >= 0 {
			collOff[i] = collOff[c.share]
			continue
		}
		collOff[i] = cbase + colls.Len()
		colls.Write([]byte{4, byte(len(c.rules)), c.region, 0})
		for _, r := range c.rules {
			p := make([]byte, 2)
			binary.BigEndian.PutUint16(p, uint16(ruleOff[r]>>2))
			colls.Write(p)
		}
		for colls.Len()%4 != 0 {
			colls.WriteByte(0)
		}
	}
	out := make([]byte, 8)
	binary.BigEndian.PutUint32(out, magic)
	binary.BigEndian.PutUint32(out[4:], version)
	for i, c := range cs {
		s := make([]byte, 4)
		copy(s, c.alpha)
		binary.BigEndian.PutUint16(s[2:], uint16(collOff[i]>>2))
		out = append(out, s...)
	}
	out = append(out, 0, 0, 0, 0)
	out = append(out, rbuf.Bytes()...)
	return append(out, colls.Bytes()...)
}

var (
	r24  = [3]uint32{2402000, 2482000, 0}
	r52  = [3]uint32{5250000, 5350000, flagDFS}
	r5ok = [3]uint32{5170000, 5250000, 0}
)

func sample() []byte {
	return build([]tc{
		{"DE", DFSETSI, [][3]uint32{r24, r5ok, r52}, -1},
		{"IN", DFSUnset, [][3]uint32{r24, r5ok, r52}, -1},
		{"XX", DFSUnset, [][3]uint32{r24, r5ok}, -1},
	})
}

func TestPatchChangesOnlyOneByte(t *testing.T) {
	in := sample()
	out, err := Patch(in, "IN", DFSETSI)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != len(in) {
		t.Fatalf("size changed %d -> %d", len(in), len(out))
	}
	diff := 0
	for i := range in {
		if in[i] != out[i] {
			diff++
		}
	}
	if diff != 1 {
		t.Fatalf("%d bytes differ, want 1", diff)
	}
	if Region(out, "IN") != "ETSI" || Region(out, "DE") != "ETSI" || Region(out, "XX") != "UNSET" {
		t.Fatalf("regions after patch: IN=%s DE=%s XX=%s", Region(out, "IN"), Region(out, "DE"), Region(out, "XX"))
	}
	if Region(in, "IN") != "UNSET" {
		t.Fatal("input was modified")
	}
}

func TestPatchSharedBlockCopiesForOneCountry(t *testing.T) {
	in := build([]tc{
		{"IN", DFSUnset, [][3]uint32{r24, r52}, -1},
		{"ZZ", DFSUnset, [][3]uint32{r24, r52}, 0}, // shares IN's block
	})
	out, err := Patch(in, "IN", DFSETSI)
	if err != nil {
		t.Fatal(err)
	}
	if Region(out, "IN") != "ETSI" {
		t.Fatalf("IN = %s", Region(out, "IN"))
	}
	if Region(out, "ZZ") != "UNSET" {
		t.Fatalf("ZZ changed to %s: a shared block must not leak", Region(out, "ZZ"))
	}
}

func TestPatchRefusals(t *testing.T) {
	in := sample()
	cases := map[string]struct {
		data   []byte
		alpha  string
		region byte
	}{
		"missing country":    {in, "FR", DFSETSI},
		"already has region": {in, "DE", DFSETSI},
		"no dfs rules":       {in, "XX", DFSETSI},
		"unset region arg":   {in, "IN", DFSUnset},
		"bad magic":          {append([]byte{0}, in[1:]...), "IN", DFSETSI},
		"truncated":          {in[:20], "IN", DFSETSI},
		"empty":              {nil, "IN", DFSETSI},
	}
	for name, c := range cases {
		if _, err := Patch(c.data, c.alpha, c.region); err == nil {
			t.Errorf("%s: expected refusal", name)
		}
	}
}

func TestVerifyCatchesOtherChanges(t *testing.T) {
	in := sample()
	out, _ := Patch(in, "IN", DFSETSI)
	bad := append([]byte(nil), out...)
	// flip a rule flag byte of the first rule
	bad[8+4*4+1] ^= flagDFS
	if err := Verify(in, bad, "IN", DFSETSI); err == nil {
		t.Fatal("a changed rule must fail verification")
	}
	if err := Verify(in, in, "IN", DFSETSI); err == nil {
		t.Fatal("an unchanged file must fail verification")
	}
}

// The real AX23 file (OpenWrt 25.12.6, wireless-regdb-2026.09.03): India has DFS-flagged rules
// and no radar region, and the patch must change India alone.
func TestPatchRealAX23Database(t *testing.T) {
	in, err := os.ReadFile("../../../docs/tests/fixtures/ax23-regulatory.db")
	if err != nil {
		t.Skip("fixture missing")
	}
	db, err := Parse(in)
	if err != nil {
		t.Fatal(err)
	}
	if c := db.Countries["IN"]; c == nil || c.Region != DFSUnset || !c.HasDFSRules() {
		t.Fatalf("IN = %+v", c)
	}
	if db.Countries["DE"].Region != DFSETSI {
		t.Fatal("DE should be ETSI")
	}
	out, err := Patch(in, "IN", DFSETSI)
	if err != nil {
		t.Fatal(err)
	}
	if Region(out, "IN") != "ETSI" {
		t.Fatalf("IN = %s", Region(out, "IN"))
	}
	changed := 0
	for k, c := range db.Countries {
		if k != "IN" && Region(out, k) != RegionName(c.Region) {
			changed++
		}
	}
	if changed != 0 {
		t.Fatalf("%d other countries changed", changed)
	}
	if len(out) > len(in)+4096 {
		t.Fatalf("grew %d -> %d", len(in), len(out))
	}
}

// Other devices carry other builds of the file. Whatever the bytes, Patch must never panic and
// must either refuse or return a file that Verify accepts.
func TestPatchNeverPanicsOnDamagedOrOtherVersions(t *testing.T) {
	in, err := os.ReadFile("../../../docs/tests/fixtures/ax23-regulatory.db")
	if err != nil {
		in = sample()
	}
	check := func(name string, data []byte) {
		out, err := Patch(data, "IN", DFSETSI)
		if err == nil {
			if verr := Verify(data, out, "IN", DFSETSI); verr != nil {
				t.Errorf("%s: patched file fails verification: %v", name, verr)
			}
		}
	}
	for n := 0; n < len(in); n += 7 {
		check("truncated", in[:n])
	}
	for i := 0; i < len(in); i += 3 {
		d := append([]byte(nil), in...)
		d[i] ^= 0xFF
		check("flipped", d)
	}
	other := append([]byte(nil), in...)
	other[7] = 21 // a future file version: refuse, never guess
	if _, err := Patch(other, "IN", DFSETSI); err == nil {
		t.Error("an unknown database version must be refused")
	}
}
