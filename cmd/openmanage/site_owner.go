package main

import (
	"net"
	"regexp"
	"sort"
	"strings"
)

// Addresses without a looked-up name are never listed raw: they are grouped by the company
// that owns them ("Google server"), from the offline DB-IP ASN table, or together as unnamed.
// Nothing is looked up outside this server.

var ownerNamePattern = regexp.MustCompile(`^[\p{L}\p{N} .&'()+_-]{1,80}$`)

var ownerSuffixes = map[string]bool{
	"llc": true, "inc": true, "inc.": true, "ltd": true, "ltd.": true, "limited": true,
	"corporation": true, "corp": true, "corp.": true, "gmbh": true, "b.v.": true,
	"co.": true, "plc": true, "s.a.": true, "pvt": true, "private": true,
}

// ownerLabel turns a registry organisation name into "<Company> server", or "" if unusable.
func ownerLabel(org string) string {
	org, _, _ = strings.Cut(strings.TrimSpace(org), ",")
	words := strings.Fields(org)
	for len(words) > 1 && ownerSuffixes[strings.ToLower(words[len(words)-1])] {
		words = words[:len(words)-1]
	}
	name := strings.Join(words, " ")
	if !ownerNamePattern.MatchString(name) {
		return ""
	}
	return name + " server"
}

// addressOwner is the owner label of a public address, or "" when unknown.
func addressOwner(ip string) string { return ownerLabel(asnLookup(ip)) }

// groupSiteRows replaces address rows with one row per owner plus one "Unnamed addresses"
// row, sorted by bytes. limit cuts named and owner rows; the unnamed total is always kept, last.
func groupSiteRows(rows []clientSiteRow, owner func(string) string, limit int) []clientSiteRow {
	out := []clientSiteRow{}
	byOwner := map[string]int{}
	unnamed := clientSiteRow{Site: "Unnamed addresses", Kind: "unnamed"}
	for _, r := range rows {
		if net.ParseIP(r.Site) == nil {
			r.Kind = "name"
			out = append(out, r)
			continue
		}
		label := owner(r.Site)
		if label == "" {
			unnamed.Addresses++
			unnamed.UpBytes += r.UpBytes
			unnamed.DownBytes += r.DownBytes
			continue
		}
		i, ok := byOwner[label]
		if !ok {
			i = len(out)
			byOwner[label] = i
			out = append(out, clientSiteRow{Site: label, Kind: "owner"})
		}
		out[i].Addresses++
		out[i].UpBytes += r.UpBytes
		out[i].DownBytes += r.DownBytes
	}
	sort.SliceStable(out, func(i, j int) bool {
		ti, tj := out[i].UpBytes+out[i].DownBytes, out[j].UpBytes+out[j].DownBytes
		if ti != tj {
			return ti > tj
		}
		return out[i].Site < out[j].Site
	})
	if len(out) > limit {
		out = out[:limit]
	}
	if unnamed.Addresses > 0 {
		out = append(out, unnamed)
	}
	return out
}
