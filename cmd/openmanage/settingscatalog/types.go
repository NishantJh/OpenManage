// Package settingscatalog describes every device setting OpenManage can show and change:
// labels, kinds, validators and risk. It is pure (no database, no SSH, no live
// configuration), so it is tested on its own. The server builds the fields for a live
// device through the builders here (docs/settings-full.md 6.2).
package settingscatalog

type Kind string

const (
	KindString   Kind = "string"
	KindEnum     Kind = "enum"
	KindBool     Kind = "bool"
	KindInt      Kind = "int"
	KindHostname Kind = "hostname"
	KindIPv4     Kind = "ipv4"
	KindList     Kind = "list"
	KindSecret   Kind = "secret"
	// KindKey is a public key (base64 text, shown in full, not a secret).
	KindKey Kind = "key"
)

// Risk says how disruptive a change to this field is. Disruptive changes need
// an explicit opt-in when applied; management-class changes additionally need typed
// device-name confirmation and a reachability preflight, because they can cut the
// path OpenManage uses to reach the device.
type Risk string

const (
	RiskSafe       Risk = "safe"
	RiskDisruptive Risk = "disruptive"
	RiskManagement Risk = "management"
)

type Field struct {
	Key            string   `json:"key"`
	Label          string   `json:"label"`
	Kind           Kind     `json:"kind"`
	Editable       bool     `json:"editable"`
	Options        []string `json:"options,omitempty"`
	Min            *int     `json:"min,omitempty"`
	Max            *int     `json:"max,omitempty"`
	Secret         bool     `json:"secret"`
	UnlockRequired bool     `json:"unlock_required"`
	// Group names the UCI section a per-device field belongs to (wireless interfaces).
	Group string `json:"group,omitempty"`
	// SectionType, when set, must match the live section type before the field is
	// readable or writable. It stops a field from silently landing on another section type.
	SectionType string `json:"-"`
	Risk        Risk   `json:"risk"`
	// Removable means a batch may delete the option (restore "absent"), not only set it.
	// Only the roaming-profile options are removable, so an undo can restore a missing value.
	Removable bool `json:"-"`
	// Management marks address fields on the interface that carries the management path.
	// Only these need the typed device name and a verified reconnect at the new address.
	Management bool `json:"management,omitempty"`
	// Level is "simple" or "advanced" (Fine-tune). TagFields sets it on the way out.
	Level string `json:"level,omitempty"`
	// PlainOption exempts a field from the secret-name heuristic when its name merely
	// contains a trigger word (ft_psk_generate_local is a flag, not a passphrase).
	PlainOption bool   `json:"-"`
	Help        string `json:"help"`
	Config      string `json:"config"`
	Section     string `json:"section"`
	Option      string `json:"option"`
	// Validate returns a problem, or "" when the value is acceptable. It is not
	// serialized; the browser only sees the metadata above.
	Validate func(string) string `json:"-"`
}

type Page struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Group    string   `json:"group"`
	Packages []string `json:"packages"`
	Fields   []Field  `json:"fields"`
}

func intPtr(v int) *int { return &v }

// maxListEntries bounds an edited list option, such as NTP servers.
const maxListEntries = 8
