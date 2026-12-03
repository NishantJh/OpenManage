package settingscatalog

import "regexp"

// SQM (smart queue) is the one settings-full slice allowed with the launch work: the SQM
// offer (OB4) and the SQM settings page (L21) must write the same options through the same
// owner. The page is shown only when the package is installed; the offer installs it first.
var sqmInterfacePattern = regexp.MustCompile(`^[A-Za-z0-9_.:@-]{1,32}$`)

func sqmInterfaceField(key, label, section, option string) Field {
	return NewField(key, label, "sqm", section, option, KindString, RiskDisruptive,
		"The network interface that carries the internet traffic; on PPPoE use the pppoe-wan device.",
		func(v string) string {
			if !sqmInterfacePattern.MatchString(v) {
				return label + " must be a network interface name"
			}
			return ""
		})
}

// SQMPage is the SQM settings page. The offer and the page share these fields.
var SQMPage = Page{
	Key: "sqm", Label: "Smart queue (SQM)", Group: "Network", Packages: []string{"sqm"},
	Fields: []Field{
		Removable(BoolField("sqm.@queue[0].enabled", "SQM on", "sqm", "@queue[0]", "enabled", RiskDisruptive, "Shape internet traffic so one busy download cannot make calls lag.")),
		Removable(sqmInterfaceField("sqm.@queue[0].interface", "Internet interface", "@queue[0]", "interface")),
		Removable(IntField("sqm.@queue[0].download", "Download speed (kbit/s)", "sqm", "@queue[0]", "download", 0, 10000000, RiskDisruptive, "The shaped download rate; about 90% of the measured speed.")),
		Removable(IntField("sqm.@queue[0].upload", "Upload speed (kbit/s)", "sqm", "@queue[0]", "upload", 0, 10000000, RiskDisruptive, "The shaped upload rate; about 90% of the measured speed.")),
		Removable(EnumField("sqm.@queue[0].qdisc", "Queue type", "sqm", "@queue[0]", "qdisc", RiskSafe, "The queue discipline. cake is the simple, robust choice.", "cake", "fq_codel", "htb", "hfsc", "sfq", "pfifo")),
		Removable(EnumField("sqm.@queue[0].script", "Shaping script", "sqm", "@queue[0]", "script", RiskSafe, "The SQM script. piece_of_cake.qos is the simple, robust choice.", "piece_of_cake.qos", "simple.qos", "simplest.qos", "layer_cake.qos")),
		Removable(EnumField("sqm.@queue[0].linklayer", "Link layer", "sqm", "@queue[0]", "linklayer", RiskSafe, "The link layer overhead model. ethernet is safe for most links.", "ethernet", "atm", "none")),
		Removable(IntField("sqm.@queue[0].overhead", "Overhead (bytes)", "sqm", "@queue[0]", "overhead", 0, 100, RiskSafe, "Per-packet overhead; 44 bytes is safe for most links.")),
	},
}

// sqmSectionKeyPattern matches the same options on a real queue section, named (sqm.eth1)
// or anonymous (sqm.@queue[0]). Stock sqm-scripts ships a named section, so the offer must
// write that section instead of assuming @queue[0].
var sqmSectionKeyPattern = regexp.MustCompile(`^sqm\.([A-Za-z0-9_@\[\]-]{1,64})\.(enabled|interface|download|upload|qdisc|script|linklayer|overhead)$`)

// SQMFieldByKey resolves an SQM option on any queue section. The returned field carries the
// caller's section so the batch engine reads and writes the section that exists.
func SQMFieldByKey(key string) (Field, bool) {
	m := sqmSectionKeyPattern.FindStringSubmatch(key)
	if m == nil {
		return Field{}, false
	}
	for _, f := range SQMPage.Fields {
		if f.Option != m[2] {
			continue
		}
		f.Key = key
		f.Section = m[1]
		return f, true
	}
	return Field{}, false
}
