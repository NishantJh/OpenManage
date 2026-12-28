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

// hostingDomains are server names of hosting companies (reverse DNS or CDN targets), not
// websites a person visits.
var hostingDomains = map[string]string{
	"1e100.net": "Google", "googleusercontent.com": "Google",
	"akamai.net": "Akamai", "akamaiedge.net": "Akamai", "akamaitechnologies.com": "Akamai",
	"edgekey.net": "Akamai", "edgesuite.net": "Akamai",
	"amazonaws.com": "Amazon", "cloudfront.net": "Amazon",
	"azureedge.net": "Microsoft", "trafficmanager.net": "Microsoft",
	"cloudflare.net": "Cloudflare", "fastly.net": "Fastly",
}

// shortOwner gives one company one row, however the registry spells its networks.
func shortOwner(label string) string {
	for _, c := range []string{"Akamai", "Amazon", "Apple", "Cloudflare", "Fastly", "Google", "Microsoft"} {
		if strings.HasPrefix(label, c+" ") || strings.HasPrefix(label, c+".com ") {
			return c + " server"
		}
	}
	return label
}

// groupSiteRows replaces address rows with one row per owner plus one "Unnamed addresses"
// row, sorted by bytes. limit cuts named and owner rows; the unnamed total is always kept, last.
func groupSiteRows(rows []clientSiteRow, owner func(string) string, limit int) []clientSiteRow {
	out := []clientSiteRow{}
	byOwner := map[string]int{}
	unnamed := clientSiteRow{Site: "Unnamed addresses", Kind: "unnamed"}
	for _, r := range rows {
		label := ""
		if net.ParseIP(r.Site) != nil {
			label = shortOwner(owner(r.Site))
		} else if company := hostingDomains[r.Site]; company != "" {
			label = company + " server"
		} else {
			r.Kind = "name"
			out = append(out, r)
			continue
		}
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
