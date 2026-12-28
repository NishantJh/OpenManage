package main

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// DNS hijack and leak check (Health, Diagnostics). It runs from the OpenManage server,
// behind the same router and provider as the other devices.

const (
	dnsOK      = "ok"
	dnsWarn    = "warn"
	dnsUnknown = "unknown"
)

type dnsFinding struct {
	Key    string `json:"key"`
	Status string `json:"status"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

func firstIP(m dnsmessage.Message) string {
	for _, r := range m.Answers {
		if a, ok := r.Body.(*dnsmessage.AResource); ok {
			return net.IP(a.A[:]).String()
		}
	}
	return ""
}

func firstTXT(m dnsmessage.Message) string {
	for _, r := range m.Answers {
		if t, ok := r.Body.(*dnsmessage.TXTResource); ok && len(t.TXT) > 0 {
			return t.TXT[0]
		}
	}
	return ""
}

// resolverExit asks through a server for whoami.akamai.net, whose answer is the address
// the question reached the internet from.
func (p dnsProbe) resolverExit(ctx context.Context, server string) (string, string) {
	m, err := p.ask(ctx, server, "whoami.akamai.net", dnsmessage.TypeA, dnsmessage.ClassINET)
	if err != nil {
		return "", ""
	}
	ip := firstIP(m)
	if ip == "" {
		return "", ""
	}
	return ip, p.owner(ip)
}

func dnsOwnerLabel(ip, owner string) string {
	if owner == "" {
		return ip
	}
	return owner + " (" + ip + ")"
}

// dnsCheckWatch hears what checkDNS is doing; cause is asked only when port 53 is taken over.
type dnsCheckWatch struct {
	step    func(string)
	finding func(dnsFinding)
	cause   func() interceptCause
}

func checkDNS(ctx context.Context, p dnsProbe, network string, watch dnsCheckWatch) []dnsFinding {
	var out []dnsFinding
	add := func(key, status, title, detail string) {
		out = append(out, dnsFinding{key, status, title, detail})
		if watch.finding != nil {
			watch.finding(out[len(out)-1])
		}
	}
	step := func(text string) {
		if watch.step != nil {
			watch.step(text)
		}
	}
	step("Checking whether something takes over plain DNS")

	// 1. Does something answer DNS for an address that has no DNS server?
	control, controlErr := p.ask(ctx, "1.1.1.1", "example.com", dnsmessage.TypeA, dnsmessage.ClassINET)
	intercepted := p.intercepted(ctx)
	var cause interceptCause
	if intercepted && watch.cause != nil {
		step("Reading your router's firewall rules")
		cause = watch.cause()
	}
	switch {
	case intercepted && cause.Cause == interceptRouter:
		to := "its own DNS server"
		if cause.To != "" {
			to = "the DNS server at " + cause.To
		}
		add("intercept", dnsOK, "Your router handles all plain DNS",
			"A firewall rule on your router sends all plain DNS to "+to+". This is normal for ad blocking or AdGuard Home.")
	case intercepted && cause.Cause == interceptBeyond:
		add("intercept", dnsWarn, "Plain DNS is intercepted beyond your router",
			"Your router has no rule that takes over port 53, so it is likely your internet provider or another box in between. Use encrypted DNS.")
	case intercepted:
		add("intercept", dnsWarn, "Plain DNS is intercepted",
			"An address with no DNS server answered. Your router or internet provider takes over port 53. If you did not set this on your router, use encrypted DNS.")
	case controlErr != nil || len(control.Answers) == 0:
		add("intercept", dnsUnknown, "Interception not checked",
			"Public DNS on port 53 did not answer, so it may be blocked here.")
	default:
		add("intercept", dnsOK, "No interception seen", "An address with no DNS server stayed silent.")
	}

	// 2. Do questions sent to a public resolver reach that resolver?
	step("Asking Cloudflare and Google who answers")
	var wrong []string
	checked := 0
	for _, want := range []struct{ name, address, owner string }{
		{"Cloudflare", "1.1.1.1", "cloudflare"},
		{"Google", "8.8.8.8", "google"},
	} {
		ip, owner := p.resolverExit(ctx, want.address)
		if owner == "" {
			continue
		}
		checked++
		if !strings.Contains(strings.ToLower(owner), want.owner) {
			wrong = append(wrong, "Asked "+want.name+", answered by "+dnsOwnerLabel(ip, owner)+".")
		}
	}
	switch {
	case len(wrong) > 0 && cause.Cause == interceptRouter:
		add("redirect", dnsOK, "Public DNS goes to your router's choice", "Expected with your router's rule. "+strings.Join(wrong, " "))
	case len(wrong) > 0:
		add("redirect", dnsWarn, "Your DNS choice is being redirected", strings.Join(wrong, " "))
	case checked == 0:
		add("redirect", dnsUnknown, "Redirection not checked", "Cloudflare and Google did not identify themselves.")
	case intercepted:
		add("redirect", dnsUnknown, "Who answers is not certain", "Answers still carry Cloudflare or Google addresses, but port 53 is intercepted.")
	default:
		add("redirect", dnsOK, "Public DNS reaches who you asked", "Questions to Cloudflare or Google were answered by them.")
	}

	if network == "" {
		add("network", dnsUnknown, "Your network's DNS not checked", "Enter the address of the DNS server your devices use, usually your router.")
		return out
	}

	// 3. Who does the network's own DNS send questions through?
	step("Asking your DNS server " + network + " where its questions come out")
	exitIP, exitOwner := p.resolverExit(ctx, network)
	if exitIP == "" {
		add("network", dnsUnknown, "Your network's DNS did not answer", "Check the address "+network+" and try again.")
	} else {
		detail := "Questions from " + network + " reach the internet from " + dnsOwnerLabel(exitIP, exitOwner) + "."
		if isp := p.internetProvider(ctx); isp != "" {
			detail += " Your internet provider is " + isp + "."
		}
		add("network", dnsOK, "Who sees your DNS", detail+" If you use a VPN or private DNS and see your provider here, DNS is leaking.")
	}

	// 4. Is "no such name" replaced with an address?
	step("Asking " + network + " for a made-up name")
	m, err := p.ask(ctx, network, randomLabel()+".com", dnsmessage.TypeA, dnsmessage.ClassINET)
	switch {
	case err != nil || (m.RCode != dnsmessage.RCodeNameError && firstIP(m) == "" && m.RCode != dnsmessage.RCodeSuccess):
		add("rewrite", dnsUnknown, "Made-up names not checked", "Your network's DNS did not give a clear answer.")
	case firstIP(m) != "" && firstIP(m) != "0.0.0.0":
		add("rewrite", dnsWarn, "Missing names are rewritten", "A name that does not exist got the address "+firstIP(m)+". Some providers do this to show ads.")
	default:
		add("rewrite", dnsOK, "Missing names stay missing", "A made-up name got no address.")
	}
	return out
}

// internetProvider asks Cloudflare over HTTPS, which port 53 redirects cannot touch, for
// this connection's public address and returns its owner.
func (p dnsProbe) internetProvider(ctx context.Context) string {
	m, err := p.ask(ctx, "https://cloudflare-dns.com/dns-query", "whoami.cloudflare", dnsmessage.TypeTXT, dnsmessage.ClassCHAOS)
	if err != nil {
		return ""
	}
	return p.owner(firstTXT(m))
}

// runDNSCheck serves POST /api/dns-tools/check.
func (a *app) runDNSCheck(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "use_dns_tools") || !allowToolRun(w, r) {
		return
	}
	var in struct {
		Network string `json:"network"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	in.Network = strings.TrimSpace(in.Network)
	if in.Network != "" && net.ParseIP(in.Network) == nil {
		writeError(w, http.StatusBadRequest, "enter an IP address, for example your router's")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	send := streamJSON(w)
	checkDNS(ctx, liveDNSProbe(), in.Network, dnsCheckWatch{
		step:    func(text string) { send(map[string]any{"type": "step", "text": text}) },
		finding: func(f dnsFinding) { send(map[string]any{"type": "finding", "finding": f}) },
		cause: func() interceptCause {
			id, address := a.dnsRouter(ctx)
			return a.dnsInterceptCause(ctx, id, address)
		},
	})
	send(map[string]any{"type": "done"})
}
