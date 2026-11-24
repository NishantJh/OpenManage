package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Connection ask cards (C5, docs/connections.md section 3): one question at a time about a
// link discovery is unsure of or contradicts. The answer is a normal user-set link
// (connections_store.go setLink), audited. "I don't know" snoozes that question for the user
// for seven days through the attention dismissal table, so it survives a restart and never
// hides another user's question.

const (
	askDeviceWhere  = "device_where"
	askSwitchWhere  = "switch_where"
	askSharedSwitch = "shared_switch"
	askSwitchPort   = "switch_port"
	askMoved        = "moved"

	askSnoozeDays = 7
	// A switch may report up to 128 ports; a port picker is generated up to the real count.
	askMaxPorts = 128

	linkSourceAsk = "ask"
)

// askKeyPart sanitizes one value for an attention key. Ports and names can contain spaces,
// brackets and other punctuation, and a key with those cannot be dismissed or answered because
// it is also a URL path segment.
func askKeyPart(value string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(value) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	out := b.String()
	if len(out) > 48 {
		out = out[:48]
	}
	return out
}

type connectionAskSubject struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// connectionAskOption is one complete answer. A port answer carries Ports and the prefilled
// ParentPort; the UI shows a port picker instead of a plain button.
type connectionAskOption struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	ParentKind string `json:"parent_kind,omitempty"`
	ParentID   string `json:"parent_id,omitempty"`
	ParentPort string `json:"parent_port,omitempty"`
	NewSwitch  string `json:"new_switch,omitempty"`
	Ports      int    `json:"ports,omitempty"`
}

type connectionAsk struct {
	Key         string                `json:"key"`
	Kind        string                `json:"kind"`
	Title       string                `json:"title"`
	Detail      string                `json:"detail"`
	Subject     connectionAskSubject  `json:"subject"`
	Recommended string                `json:"recommended"`
	Options     []connectionAskOption `json:"options"`
	Since       time.Time             `json:"since"`

	// Internal context for the answer: the shared segment or the current parent. Never sent.
	parentKind string
	parentID   string
	parentPort string
}

type connectionAsksResponse struct {
	Ask   *connectionAsk `json:"ask"`
	Total int            `json:"total"`
}

type connectionAskAnswer struct {
	Option string `json:"option"`
	Port   string `json:"port,omitempty"`
}

type askDevice struct {
	ID   string
	Name string
	Role string
}

type askSwitch struct {
	ID        string
	Name      string
	PortCount int
	CreatedAt time.Time
}

type askEvidence struct {
	ChildPort  string
	ParentKind string
	ParentID   string
	ParentPort string
	ObservedAt time.Time
}

// loadConnectionAsks derives the questions from stored links. It contacts no device and
// changes nothing.
func loadConnectionAsks(ctx context.Context, q linkQuerier) ([]connectionAsk, error) {
	deviceRows, err := q.Query(ctx, `SELECT id::text, name, role FROM devices ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	devices := map[string]askDevice{}
	routerID := ""
	for deviceRows.Next() {
		var d askDevice
		if err := deviceRows.Scan(&d.ID, &d.Name, &d.Role); err != nil {
			deviceRows.Close()
			return nil, err
		}
		devices[d.ID] = d
		if d.Role == "router" && routerID == "" {
			routerID = d.ID
		}
	}
	deviceRows.Close()
	if err := deviceRows.Err(); err != nil {
		return nil, err
	}

	switchRows, err := q.Query(ctx, `SELECT id::text, name, port_count, created_at FROM network_switches ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	switches := map[string]askSwitch{}
	usedNames := map[string]bool{}
	for switchRows.Next() {
		var s askSwitch
		if err := switchRows.Scan(&s.ID, &s.Name, &s.PortCount, &s.CreatedAt); err != nil {
			switchRows.Close()
			return nil, err
		}
		switches[s.ID] = s
		usedNames[strings.ToLower(s.Name)] = true
	}
	switchRows.Close()
	if err := switchRows.Err(); err != nil {
		return nil, err
	}

	links, err := loadLinks(ctx, q)
	if err != nil {
		return nil, err
	}
	evidence, err := loadNewestLinkEvidence(ctx, q)
	if err != nil {
		return nil, err
	}

	name := func(kind, id string) string {
		switch kind {
		case linkDevice:
			if d, ok := devices[id]; ok {
				return d.Name
			}
		case linkSwitch:
			if s, ok := switches[id]; ok {
				return s.Name
			}
		case linkInternet:
			return "the internet"
		}
		return ""
	}
	nodeLabel := func(kind, id, port string) string {
		n := name(kind, id)
		if n == "" {
			n = "something else"
		}
		if port != "" {
			return n + ", port " + port
		}
		return n
	}
	sortedSwitches := make([]askSwitch, 0, len(switches))
	for _, s := range switches {
		sortedSwitches = append(sortedSwitches, s)
	}
	sort.Slice(sortedSwitches, func(i, j int) bool {
		if strings.ToLower(sortedSwitches[i].Name) != strings.ToLower(sortedSwitches[j].Name) {
			return strings.ToLower(sortedSwitches[i].Name) < strings.ToLower(sortedSwitches[j].Name)
		}
		return sortedSwitches[i].ID < sortedSwitches[j].ID
	})
	switchOptions := func(exclude string) []connectionAskOption {
		out := []connectionAskOption{}
		for _, s := range sortedSwitches {
			if s.ID == exclude {
				continue
			}
			out = append(out, connectionAskOption{
				ID: "switch:" + s.ID, Label: "Into " + s.Name,
				ParentKind: linkSwitch, ParentID: s.ID,
			})
		}
		return out
	}

	linkByChild := map[string]networkLink{}
	for _, l := range links {
		linkByChild[linkNodeKey(l.ChildKind, l.ChildID)] = l
	}

	out := []connectionAsk{}
	for _, l := range links {
		if l.ChildKind == linkClient {
			continue
		}
		childName := name(l.ChildKind, l.ChildID)
		if childName == "" {
			continue
		}
		ev, hasEv := evidence[linkNodeKey(l.ChildKind, l.ChildID)]
		subject := connectionAskSubject{Kind: l.ChildKind, ID: l.ChildID, Name: childName}

		if l.State == linkConflict || l.State == linkUnknown {
			if l.State == linkConflict {
				out = append(out, movedAsk(l, ev, hasEv, subject, nodeLabel))
				continue
			}
			// An unknown row names no usable parent: ask where the node is plugged in.
			out = append(out, whereAsk(l, subject, routerID, name, sortedSwitches, usedNames))
			continue
		}
		if l.State == linkConfirmed && shiftedEvidence(l, ev, hasEv) {
			out = append(out, movedAsk(l, ev, hasEv, subject, nodeLabel))
			continue
		}
		if l.ParentKind == linkSwitch && l.ParentPort == "" {
			out = append(out, switchPortAsk(l, subject, switches))
		}
	}

	// A switch that other nodes sit behind but that has no uplink of its own.
	parents := map[string]bool{}
	for _, l := range links {
		if l.ParentKind == linkSwitch {
			parents[l.ParentID] = true
		}
	}
	for _, s := range sortedSwitches {
		if !parents[s.ID] || linkByChildExists(linkByChild, linkSwitch, s.ID) {
			continue
		}
		out = append(out, switchWhereAsk(s, routerID, switchOptions(s.ID)))
	}

	// Two or more nodes sharing one parent port: a switch is there.
	type segment struct {
		parentKind, parentID, parentPort string
		links                            []networkLink
	}
	groups := map[string]*segment{}
	order := []string{}
	for _, l := range links {
		if l.ChildKind == linkClient || l.ParentKind == linkInternet || l.ParentPort == "" {
			continue
		}
		if l.State == linkConflict {
			continue
		}
		k := l.ParentKind + ":" + l.ParentID + ":" + l.ParentPort
		g, ok := groups[k]
		if !ok {
			g = &segment{parentKind: l.ParentKind, parentID: l.ParentID, parentPort: l.ParentPort}
			groups[k] = g
			order = append(order, k)
		}
		g.links = append(g.links, l)
	}
	for _, k := range order {
		g := groups[k]
		if len(g.links) < 2 || segmentHasSwitch(g.links) {
			continue
		}
		parentName := name(g.parentKind, g.parentID)
		if parentName == "" {
			continue
		}
		out = append(out, sharedSwitchAsk(g.parentKind, g.parentID, g.parentPort, parentName, g.links, name, sortedSwitches, usedNames, g.links[0].FirstSeen))
	}

	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := askRank(out[i].Kind), askRank(out[j].Kind)
		if ri != rj {
			return ri < rj
		}
		if !out[i].Since.Equal(out[j].Since) {
			return out[i].Since.Before(out[j].Since)
		}
		return out[i].Key < out[j].Key
	})
	return out, nil
}

func linkNodeKey(kind, id string) string { return kind + ":" + id }

func linkByChildExists(links map[string]networkLink, kind, id string) bool {
	_, ok := links[linkNodeKey(kind, id)]
	return ok
}

func segmentHasSwitch(links []networkLink) bool {
	for _, l := range links {
		if l.ChildKind == linkSwitch {
			return true
		}
	}
	return false
}

func askRank(kind string) int {
	switch kind {
	case askMoved:
		return 0
	case askSwitchWhere:
		return 1
	case askSharedSwitch:
		return 2
	case askSwitchPort:
		return 3
	case askDeviceWhere:
		return 4
	default:
		return 5
	}
}

// shiftedEvidence reports whether the newest observation names a different parent than the
// stored link. Empty evidence fields mean "not seen", so they never claim a move.
func shiftedEvidence(l networkLink, ev askEvidence, has bool) bool {
	if !has || l.State == linkUnknown {
		return false
	}
	return (ev.ParentKind != "" && ev.ParentKind != l.ParentKind) ||
		(ev.ParentID != "" && ev.ParentID != l.ParentID) ||
		(ev.ParentPort != "" && ev.ParentPort != l.ParentPort)
}

func loadNewestLinkEvidence(ctx context.Context, q linkQuerier) (map[string]askEvidence, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (child_kind, child_id) child_kind, child_id, child_port,
		parent_kind, parent_id, parent_port, observed_at
		FROM network_link_evidence ORDER BY child_kind, child_id, observed_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]askEvidence{}
	for rows.Next() {
		var kind, id string
		var e askEvidence
		if err := rows.Scan(&kind, &id, &e.ChildPort, &e.ParentKind, &e.ParentID, &e.ParentPort, &e.ObservedAt); err != nil {
			return nil, err
		}
		out[linkNodeKey(kind, id)] = e
	}
	return out, rows.Err()
}

// whereAsk asks where a node with no usable link is plugged in. The recommended answer is
// the parent the store already guessed, else the router.
func whereAsk(l networkLink, subject connectionAskSubject, routerID string,
	name func(kind, id string) string, switches []askSwitch, usedNames map[string]bool) connectionAsk {
	optID := func(kind, id string) string {
		if kind == linkDevice && id == routerID {
			return "router"
		}
		return "switch:" + id
	}
	options := []connectionAskOption{}
	recommended := ""
	port := l.ParentPort
	routerPort := ""
	if l.ParentKind == linkDevice {
		routerPort = port
	}
	if routerID != "" {
		options = append(options, connectionAskOption{
			ID: "router", Label: "Into the router" + portHint(routerPort),
			ParentKind: linkDevice, ParentID: routerID, ParentPort: routerPort,
		})
		recommended = "router"
	}
	for _, s := range switches {
		if subject.Kind == linkSwitch && s.ID == subject.ID {
			continue
		}
		if s.ID == l.ParentID && l.ParentKind == linkSwitch {
			continue
		}
		options = append(options, connectionAskOption{
			ID: "switch:" + s.ID, Label: "Into " + s.Name,
			ParentKind: linkSwitch, ParentID: s.ID,
		})
	}
	if l.ParentKind == linkSwitch && l.ParentID != "" {
		if s, ok := switchByID(switches, l.ParentID); ok {
			options = append(options, connectionAskOption{
				ID: "switch:" + s.ID, Label: "Into " + s.Name,
				ParentKind: linkSwitch, ParentID: s.ID,
			})
			recommended = optID(linkSwitch, s.ID)
		}
	}
	if l.ParentKind == linkDevice && l.ParentID != "" && l.ParentID != routerID {
		if n := name(l.ParentKind, l.ParentID); n != "" {
			options = append(options, connectionAskOption{
				ID: "device:" + l.ParentID, Label: "Into " + n,
				ParentKind: linkDevice, ParentID: l.ParentID, ParentPort: port,
			})
			recommended = "device:" + l.ParentID
		}
	}
	suggested := suggestSwitchName(subject.Name, usedNames)
	options = append(options, connectionAskOption{ID: "new_switch", Label: "Add a switch", NewSwitch: suggested})
	options = append(options, connectionAskOption{ID: "dont_know", Label: "I don't know"})
	if recommended == "" && len(options) > 0 {
		recommended = options[0].ID
	}
	title := "Where is " + subject.Name + " plugged in?"
	detail := "OpenManage cannot see a cable for this device. Pick the router or the switch it is plugged into."
	return connectionAsk{
		Key: "connection:" + askDeviceWhere + ":" + subject.ID, Kind: askDeviceWhere,
		Title: title, Detail: detail, Subject: subject, Recommended: recommended, Options: options,
		Since: l.FirstSeen, parentKind: l.ParentKind, parentID: l.ParentID, parentPort: l.ParentPort,
	}
}

func switchByID(switches []askSwitch, id string) (askSwitch, bool) {
	for _, s := range switches {
		if s.ID == id {
			return s, true
		}
	}
	return askSwitch{}, false
}

func portHint(port string) string {
	if port == "" {
		return ""
	}
	return ": port " + port
}

func switchWhereAsk(s askSwitch, routerID string, switchOptions []connectionAskOption) connectionAsk {
	options := []connectionAskOption{}
	recommended := ""
	if routerID != "" {
		options = append(options, connectionAskOption{
			ID: "router", Label: "Into the router", ParentKind: linkDevice, ParentID: routerID,
		})
		recommended = "router"
	}
	options = append(options, switchOptions...)
	options = append(options, connectionAskOption{ID: "dont_know", Label: "I don't know"})
	if recommended == "" && len(options) > 0 {
		recommended = options[0].ID
	}
	return connectionAsk{
		Key: "connection:" + askSwitchWhere + ":" + s.ID, Kind: askSwitchWhere,
		Title:       s.Name + " — what is it plugged into?",
		Detail:      "This switch has devices behind it, but OpenManage does not know where the switch itself is plugged in.",
		Subject:     connectionAskSubject{Kind: linkSwitch, ID: s.ID, Name: s.Name},
		Recommended: recommended, Options: options, Since: s.CreatedAt,
	}
}

func sharedSwitchAsk(parentKind, parentID, parentPort, parentName string, members []networkLink,
	name func(kind, id string) string, switches []askSwitch, usedNames map[string]bool, since time.Time) connectionAsk {
	memberNames := []string{}
	options := []connectionAskOption{}
	recommended := ""
	for _, s := range switches {
		options = append(options, connectionAskOption{
			ID: "switch:" + s.ID, Label: "Yes, it is " + s.Name,
			ParentKind: linkSwitch, ParentID: s.ID,
		})
	}
	// Never recommend the alphabetically first switch: only a single known switch is a real
	// guess. With none or several, creating the suggested new switch is the safe default.
	if len(options) == 1 {
		recommended = options[0].ID
	}
	suggested := suggestSwitchName(parentName, usedNames)
	options = append(options, connectionAskOption{ID: "new_switch", Label: "Another switch: " + suggested, NewSwitch: suggested})
	if recommended == "" {
		recommended = "new_switch"
	}
	options = append(options, connectionAskOption{ID: "dont_know", Label: "I don't know"})
	for _, l := range members {
		if n := name(l.ChildKind, l.ChildID); n != "" {
			memberNames = append(memberNames, n)
		}
	}
	title := parentName + " port " + parentPort + " carries several devices"
	detail := "Several devices share this port, so a switch is there."
	if len(memberNames) >= 2 {
		detail = strings.Join(memberNames, ", ") + " share " + parentName + " port " + parentPort +
			", so a switch is there. Is it one of these?"
	}
	return connectionAsk{
		Key:  "connection:" + askSharedSwitch + ":" + parentID + ":" + askKeyPart(parentPort),
		Kind: askSharedSwitch, Title: title, Detail: detail,
		Subject:     connectionAskSubject{Kind: parentKind, ID: parentID, Name: parentName},
		Recommended: recommended, Options: options, Since: since,
		parentKind: parentKind, parentID: parentID, parentPort: parentPort,
	}
}

func switchPortAsk(l networkLink, subject connectionAskSubject, switches map[string]askSwitch) connectionAsk {
	ports := 24
	if s, ok := switches[l.ParentID]; ok && s.PortCount > 0 {
		ports = s.PortCount
	}
	if ports > askMaxPorts {
		ports = askMaxPorts
	}
	if ports < 1 {
		ports = 1
	}
	port := l.ParentPort
	if port == "" {
		port = "1"
	}
	parentName := subject.Name
	if s, ok := switches[l.ParentID]; ok {
		parentName = s.Name
	}
	return connectionAsk{
		Key: "connection:" + askSwitchPort + ":" + subject.ID, Kind: askSwitchPort,
		Title:       "Which port of " + parentName + " goes to " + subject.Name + "?",
		Detail:      "The switch port is not known yet. Pick the port the cable is in.",
		Subject:     subject,
		Recommended: "port",
		Options: []connectionAskOption{
			{ID: "port", Label: "Save the port", ParentKind: linkSwitch, ParentID: l.ParentID, ParentPort: port, Ports: ports},
			{ID: "dont_know", Label: "I don't know"},
		},
		Since: l.FirstSeen, parentKind: linkSwitch, parentID: l.ParentID, parentPort: port,
	}
}

func movedAsk(l networkLink, ev askEvidence, hasEv bool, subject connectionAskSubject,
	nodeLabel func(kind, id, port string) string) connectionAsk {
	target := connectionAskOption{ID: "update", Label: "Yes, update", ParentKind: l.ParentKind, ParentID: l.ParentID, ParentPort: l.ParentPort}
	detail := "The saved wiring and what the devices report do not agree."
	if hasEv {
		target = connectionAskOption{ID: "update", Label: "Yes, update", ParentKind: ev.ParentKind, ParentID: ev.ParentID, ParentPort: ev.ParentPort}
		old := nodeLabel(l.ParentKind, l.ParentID, l.ParentPort)
		now := nodeLabel(ev.ParentKind, ev.ParentID, ev.ParentPort)
		if old != now {
			detail = "It was on " + old + ". It now looks like it is on " + now + "."
		}
	}
	if target.ParentKind == linkDevice && target.ParentID == "" {
		target.ParentKind = linkInternet
	}
	sameParent := target.ParentKind == l.ParentKind && target.ParentID == l.ParentID && target.ParentPort == l.ParentPort
	var options []connectionAskOption
	if sameParent {
		// Writing the same link only confirms what is already stored, so "keep this" is honest.
		target.Label = "Keep this"
		options = []connectionAskOption{target, {ID: "dont_know", Label: "I don't know"}}
	} else {
		target.Label = "Yes, update"
		options = []connectionAskOption{target, {ID: "keep", Label: "No, keep mine"},
			{ID: "dont_know", Label: "I don't know"}}
	}
	return connectionAsk{
		Key: "connection:" + askMoved + ":" + subject.ID, Kind: askMoved,
		Title:  subject.Name + " looks moved",
		Detail: detail, Subject: subject, Recommended: "update",
		Options: options,
		Since:   l.FirstSeen, parentKind: l.ParentKind, parentID: l.ParentID, parentPort: l.ParentPort,
	}
}

// suggestSwitchName returns a short name that is not already in the inventory.
func suggestSwitchName(base string, used map[string]bool) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "New"
	}
	if !strings.Contains(strings.ToLower(base), "switch") {
		base += " switch"
	}
	runes := []rune(base)
	if len(runes) > 56 {
		base = string(runes[:56])
	}
	name := base
	for i := 2; used[strings.ToLower(name)]; i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	return name
}

// listConnectionAsks serves GET /api/connections/asks: the one question to show next, plus
// how many are waiting. Any signed-in role may read; answers are admin-only.
func (a *app) listConnectionAsks(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_connection_asks") {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	user, ok := r.Context().Value(userContextKey).(authUser)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	asks, err := loadConnectionAsks(r.Context(), a.db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load connection questions")
		return
	}
	dismissed, err := a.loadAttentionDismissals(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load hidden questions")
		return
	}
	visible := make([]connectionAsk, 0, len(asks))
	for _, ask := range asks {
		if _, hidden := dismissed[ask.Key]; hidden {
			continue
		}
		visible = append(visible, ask)
	}
	out := connectionAsksResponse{Total: len(visible)}
	if len(visible) > 0 {
		out.Ask = &visible[0]
	}
	writeJSON(w, http.StatusOK, out)
}

// answerConnectionAsk serves POST /api/connections/asks/{key}/answer with
// {"option": "<option id>", "port": "<port, for a port answer>"}. Every answer writes a
// confirmed link through setLink, except "I don't know" (and "No, keep mine") which snooze
// the question for this user for seven days. Admin only.
func (a *app) answerConnectionAsk(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "answer_connection_ask") {
		return
	}
	key := r.PathValue("key")
	if !attentionKeyRe.MatchString(key) {
		writeError(w, http.StatusBadRequest, "invalid question")
		return
	}
	var in connectionAskAnswer
	if err := decodeJSONBody(w, r, 1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid answer")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	asks, err := loadConnectionAsks(ctx, a.db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load connection questions")
		return
	}
	var ask *connectionAsk
	for i := range asks {
		if asks[i].Key == key {
			ask = &asks[i]
			break
		}
	}
	if ask == nil {
		writeError(w, http.StatusNotFound, "this question is already answered")
		return
	}
	var opt *connectionAskOption
	for i := range ask.Options {
		if ask.Options[i].ID == in.Option {
			opt = &ask.Options[i]
			break
		}
	}
	if opt == nil {
		writeError(w, http.StatusBadRequest, "pick one of the answers offered")
		return
	}
	if opt.ID == "port" {
		in.Port = strings.TrimSpace(in.Port)
		n := 0
		if _, err := fmt.Sscanf(in.Port, "%d", &n); err != nil || n < 1 || n > opt.Ports || fmt.Sprint(n) != in.Port {
			writeError(w, http.StatusBadRequest, "pick a port number from the list")
			return
		}
		opt.ParentPort = in.Port
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the answer")
		return
	}
	defer tx.Rollback(ctx)
	if opt.ID == "dont_know" || opt.ID == "keep" {
		if err = a.snoozeConnectionAsk(ctx, tx, user.ID, key, opt.ID); err != nil {
			writeError(w, http.StatusInternalServerError, "could not save the answer")
			return
		}
	} else {
		var affected []string
		affected, err = applyConnectionAskAnswer(ctx, tx, *ask, *opt, user.ID)
		if err != nil {
			if errors.Is(err, errBadLink) {
				writeError(w, http.StatusBadRequest, "that answer would not make a valid link; pick another")
				return
			}
			writeError(w, http.StatusInternalServerError, "could not save the answer")
			return
		}
		if err = insertAuditEvent(ctx, tx, user.ID, "connections.ask.answer", "connections_ask", key,
			map[string]string{"kind": ask.Kind, "subject_kind": ask.Subject.Kind,
				"subject_id": ask.Subject.ID, "option": opt.ID,
				"affected": strings.Join(affected, ","), "affected_count": fmt.Sprint(len(affected))}); err != nil {
			writeError(w, http.StatusInternalServerError, "could not save the answer")
			return
		}
	}
	defer a.invalidateNetworkState()
	a.attention.invalidate()
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the answer")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) snoozeConnectionAsk(ctx context.Context, tx pgx.Tx, userID, key, reason string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM attention_dismissals WHERE dismissed_until <= NOW()`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO attention_dismissals (user_id, item_key, dismissed_until)
		VALUES ($1, $2, NOW() + make_interval(days => $3))
		ON CONFLICT (user_id, item_key) DO UPDATE SET dismissed_until=EXCLUDED.dismissed_until`,
		userID, key, askSnoozeDays); err != nil {
		return err
	}
	if err := setUserFact(ctx, tx, ufDismissal, "attention:"+userID+":"+key, userID, false); err != nil {
		return err
	}
	return insertAuditEvent(ctx, tx, userID, "connections.ask.snooze", "connections_ask", key,
		map[string]string{"reason": reason, "days": fmt.Sprint(askSnoozeDays)})
}

// applyConnectionAskAnswer turns one offered answer into confirmed links and returns the
// children it wrote (kind:id) so the audit can name every affected link.
func applyConnectionAskAnswer(ctx context.Context, tx pgx.Tx, ask connectionAsk, opt connectionAskOption, userID string) ([]string, error) {
	switch ask.Kind {
	case askSharedSwitch:
		parentKind, parentID, parentPort := ask.parentKind, ask.parentID, ask.parentPort
		switchID := opt.ParentID
		if opt.NewSwitch != "" {
			if !validNetworkSwitchName(opt.NewSwitch) {
				return nil, errBadLink
			}
			if err := tx.QueryRow(ctx, `INSERT INTO network_switches(name) VALUES($1) RETURNING id::text`, opt.NewSwitch).Scan(&switchID); err != nil {
				return nil, err
			}
			if err := setUserFact(ctx, tx, ufSwitch, switchID, userID, false); err != nil {
				return nil, err
			}
		}
		if switchID == "" {
			return nil, errBadLink
		}
		if err := setLink(ctx, tx, networkLink{ChildKind: linkSwitch, ChildID: switchID,
			ParentKind: parentKind, ParentID: parentID, ParentPort: parentPort, Source: linkSourceAsk}, userID); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT child_kind, child_id, child_port, medium FROM network_links
			WHERE parent_kind=$1 AND parent_id=$2 AND parent_port=$3 AND child_kind IN ('device','switch')`,
			parentKind, parentID, parentPort)
		if err != nil {
			return nil, err
		}
		type member struct{ kind, id, port, medium string }
		members := []member{}
		for rows.Next() {
			var m member
			if err := rows.Scan(&m.kind, &m.id, &m.port, &m.medium); err != nil {
				rows.Close()
				return nil, err
			}
			if m.kind == linkSwitch && m.id == switchID {
				continue
			}
			members = append(members, m)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		affected := make([]string, 0, len(members))
		for _, m := range members {
			if err := setLink(ctx, tx, networkLink{ChildKind: m.kind, ChildID: m.id, ChildPort: m.port,
				ParentKind: linkSwitch, ParentID: switchID, Medium: m.medium, Source: linkSourceAsk}, userID); err != nil {
				return nil, err
			}
			affected = append(affected, m.kind+":"+m.id)
		}
		return affected, nil
	case askSwitchPort:
		current, ok, err := currentLink(ctx, tx, ask.Subject.Kind, ask.Subject.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errBadLink
		}
		return nil, setLink(ctx, tx, networkLink{ChildKind: current.ChildKind, ChildID: current.ChildID,
			ChildPort: current.ChildPort, ParentKind: current.ParentKind, ParentID: current.ParentID,
			ParentPort: opt.ParentPort, Medium: current.Medium, Source: linkSourceAsk}, userID)
	default:
		childKind, childID := ask.Subject.Kind, ask.Subject.ID
		current, _, err := currentLink(ctx, tx, childKind, childID)
		if err != nil {
			return nil, err
		}
		parentKind, parentID := opt.ParentKind, opt.ParentID
		if opt.NewSwitch != "" {
			if !validNetworkSwitchName(opt.NewSwitch) {
				return nil, errBadLink
			}
			if err := tx.QueryRow(ctx, `INSERT INTO network_switches(name) VALUES($1) RETURNING id::text`, opt.NewSwitch).Scan(&parentID); err != nil {
				return nil, err
			}
			if err := setUserFact(ctx, tx, ufSwitch, parentID, userID, false); err != nil {
				return nil, err
			}
			parentKind = linkSwitch
		}
		medium := current.Medium
		if medium == "" {
			medium = mediumCable
		}
		return nil, setLink(ctx, tx, networkLink{ChildKind: childKind, ChildID: childID, ChildPort: current.ChildPort,
			ParentKind: parentKind, ParentID: parentID, ParentPort: opt.ParentPort, Medium: medium,
			Source: linkSourceAsk}, userID)
	}
}

func currentLink(ctx context.Context, tx pgx.Tx, kind, id string) (networkLink, bool, error) {
	var l networkLink
	err := tx.QueryRow(ctx, `SELECT `+networkLinkColumns+` FROM network_links WHERE child_kind=$1 AND child_id=$2`, kind, id).
		Scan(&l.ChildKind, &l.ChildID, &l.ChildPort, &l.ParentKind, &l.ParentID, &l.ParentPort,
			&l.Medium, &l.State, &l.Confidence, &l.Source, &l.FirstSeen, &l.LastSeen, &l.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return networkLink{}, false, nil
	}
	if err != nil {
		return networkLink{}, false, err
	}
	return l, true, nil
}

// connectionAskAttention builds the one ask item for the feed, plus the caller's snoozed asks
// for the Hidden list. It runs after the cached feed because snoozes are per user; the caller
// passes the dismissals it already loaded so the feed reads them once.
func (a *app) connectionAskAttention(ctx context.Context, dismissed map[string]time.Time) (*attentionItem, []attentionDismissed, error) {
	asks, err := loadConnectionAsks(ctx, a.db)
	if err != nil {
		return nil, nil, err
	}
	hidden := []attentionDismissed{}
	visible := []connectionAsk{}
	for _, ask := range asks {
		if until, ok := dismissed[ask.Key]; ok {
			hidden = append(hidden, attentionDismissed{attentionItem: connectionAskAttentionItem(ask), DismissedUntil: until})
			continue
		}
		visible = append(visible, ask)
	}
	if len(visible) == 0 {
		return nil, hidden, nil
	}
	item := connectionAskAttentionItem(visible[0])
	if len(visible) > 1 {
		item.Detail += fmt.Sprintf(" %d more question(s) follow this one.", len(visible)-1)
	}
	return &item, hidden, nil
}

func connectionAskAttentionItem(ask connectionAsk) attentionItem {
	item := attentionItem{
		Key: ask.Key, Severity: "note", Source: "connections", Title: ask.Title, Detail: ask.Detail,
		Evidence:    attentionEvidence{From: attentionTime(ask.Since)},
		Action:      attentionAction{Kind: "navigate", Path: "/network?focus=" + ask.Key, Label: "Answer"},
		Since:       ask.Since,
		Dismissible: true,
		Ask:         &ask,
	}
	if ask.Subject.Kind == linkDevice {
		item.Devices = []attentionDevice{{ID: ask.Subject.ID, Name: ask.Subject.Name}}
	}
	return item
}
