package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// AE1 (docs/handoffs/ext-ao-easy.md): a "prepare a fresh device" run owns one ed25519 key
// pair. The public half goes into the command the person runs; the private half is sealed in
// the run row and used only by AE2's discovery. The row is deleted at adopt or after an hour.
const firstContactRunTTL = time.Hour

var errFirstContactRunExpired = errors.New("this setup run has expired; start again")

type firstContactRun struct {
	ID          string
	AddressMode string
	PublicKey   string
	ExpiresAt   time.Time
	AdoptedAt   *time.Time
}

// firstContactPublicKeyPattern accepts only the line generateManagementKey produces, so a
// value that reaches a shell cannot carry quotes or spaces beyond the comment.
var firstContactPublicKeyPattern = regexp.MustCompile(`^ssh-ed25519 [A-Za-z0-9+/=]{20,} [A-Za-z0-9._-]{1,64}$`)

func firstContactRunAAD(id string) string { return "openmanage:first-contact-run:v1:" + id }

// pruneExpiredFirstContactRuns deletes expired setup runs (including their sealed private keys)
// from the database and drops their in-memory scan state.
func (a *app) pruneExpiredFirstContactRuns(ctx context.Context) {
	if a.db != nil {
		_, _ = a.db.Exec(ctx, `DELETE FROM first_contact_runs WHERE expires_at < NOW()`)
	}
	a.firstContactScans.pruneExpired(a.fcNow())
}

// getOrCreateFirstContactRun prunes expired runs, reuses the newest open unexpired run for the
// same user, role and address mode when present, or generates a new ed25519 setup key pair
// and seals the private half with the run id as AAD.
func (a *app) getOrCreateFirstContactRun(ctx context.Context, userID, role, mode string) (firstContactRun, error) {
	a.pruneExpiredFirstContactRuns(ctx)
	key, err := encryptionKey()
	if err != nil {
		return firstContactRun{}, err
	}
	if role == "" {
		role = setupRoleAP
	}
	if validUUID(userID) {
		var existing firstContactRun
		var sealed []byte
		err := a.db.QueryRow(ctx, `SELECT id::text,address_mode,public_key,private_key_ciphertext,expires_at,adopted_at
			FROM first_contact_runs
			WHERE user_id=$1 AND role=$2 AND address_mode=$3 AND adopted_at IS NULL AND expires_at > NOW()
			ORDER BY created_at DESC LIMIT 1`, userID, role, mode).
			Scan(&existing.ID, &existing.AddressMode, &existing.PublicKey, &sealed, &existing.ExpiresAt, &existing.AdoptedAt)
		if err == nil {
			if plain, oerr := openSecret(key, sealed, firstContactRunAAD(existing.ID)); oerr == nil {
				zeroBytes(plain)
				return existing, nil
			}
		}
	}
	privatePEM, publicLine, err := generateManagementKey()
	if err != nil {
		return firstContactRun{}, err
	}
	defer zeroBytes(privatePEM)
	if !firstContactPublicKeyPattern.MatchString(publicLine) {
		return firstContactRun{}, fmt.Errorf("generated setup key is not a plain ed25519 line")
	}
	run := firstContactRun{AddressMode: mode, PublicKey: publicLine, ExpiresAt: time.Now().Add(firstContactRunTTL)}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return firstContactRun{}, err
	}
	defer tx.Rollback(ctx)
	var uidParam any
	if validUUID(userID) {
		uidParam = userID
	}
	if err := tx.QueryRow(ctx, `INSERT INTO first_contact_runs(user_id,role,address_mode,public_key,private_key_ciphertext,expires_at)
		VALUES($1,$2,$3,$4,'\x00',$5) RETURNING id::text`, uidParam, role, mode, publicLine, run.ExpiresAt).Scan(&run.ID); err != nil {
		return firstContactRun{}, err
	}
	sealed, err := sealSecret(key, privatePEM, firstContactRunAAD(run.ID))
	if err != nil {
		return firstContactRun{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE first_contact_runs SET private_key_ciphertext=$2 WHERE id=$1`, run.ID, sealed); err != nil {
		return firstContactRun{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return firstContactRun{}, err
	}
	return run, nil
}

// loadFirstContactRun prunes expired runs and opens the sealed private key for AE2. An expired
// or adopted run is refused; the caller never sees a key it may not use.
func (a *app) loadFirstContactRun(ctx context.Context, id string) (firstContactRun, []byte, error) {
	a.pruneExpiredFirstContactRuns(ctx)
	var run firstContactRun
	var sealed []byte
	err := a.db.QueryRow(ctx, `SELECT id::text,address_mode,public_key,private_key_ciphertext,expires_at,adopted_at
		FROM first_contact_runs WHERE id=$1`, id).
		Scan(&run.ID, &run.AddressMode, &run.PublicKey, &sealed, &run.ExpiresAt, &run.AdoptedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return firstContactRun{}, nil, errFirstContactRunExpired
	}
	if err != nil {
		return firstContactRun{}, nil, err
	}
	if run.AdoptedAt != nil || time.Now().After(run.ExpiresAt) {
		a.deleteFirstContactRun(ctx, run.ID)
		return firstContactRun{}, nil, errFirstContactRunExpired
	}
	key, err := encryptionKey()
	if err != nil {
		return firstContactRun{}, nil, err
	}
	privatePEM, err := openSecret(key, sealed, firstContactRunAAD(run.ID))
	if err != nil {
		return firstContactRun{}, nil, err
	}
	return run, privatePEM, nil
}

func (a *app) deleteFirstContactRun(ctx context.Context, id string) {
	a.firstContactScans.delete(id)
	if a.db != nil {
		_, _ = a.db.Exec(ctx, `DELETE FROM first_contact_runs WHERE id=$1`, id)
	}
}

// firstContactRunHostname is the name the person can look for in the router's device list.
func firstContactRunHostname(id string) string {
	clean := strings.ToLower(strings.ReplaceAll(id, "-", ""))
	if len(clean) > 6 {
		clean = clean[:6]
	}
	return "OM-AP-" + clean
}

// firstContactFollowLines leaves the AP a DHCP client with no server and no IPv6 handout, and
// installs the run's public key. The address change is last, so SSH stays reachable on the PC
// cable until the background restart. Double quotes keep the key line safe inside sshWrap's
// single-quoted command.
func firstContactFollowLines(publicLine, hostname string) []string {
	keyLine := `umask 077; f=/etc/dropbear/authorized_keys; mkdir -p /etc/dropbear; touch "$f"; chmod 600 "$f"; ` +
		`grep -qxF "` + publicLine + `" "$f" || printf "%s\n" "` + publicLine + `" >> "$f"`
	return []string{
		"uci set dhcp.lan.ignore='1'",
		"uci set dhcp.lan.dhcpv6='disabled'",
		"uci set dhcp.lan.ra='disabled'",
		"uci set dhcp.lan.ndp='disabled'",
		keyLine,
		"uci set network.lan.hostname='" + hostname + "'",
		"uci set network.lan.proto='dhcp'",
		"uci -q delete network.lan.ipaddr",
		"uci -q delete network.lan.netmask",
		"uci -q delete network.lan.gateway",
		"uci -q delete network.lan.dns",
		"uci -q delete network.lan.ip6assign",
		"uci commit dhcp",
		"uci commit network",
		`echo "Done. Unplug me and plug me into your router."`,
		"(sleep 2; /etc/init.d/odhcpd restart; /etc/init.d/network restart) >/dev/null 2>&1 &",
	}
}

func firstContactFollowUndoLines(publicLine string) []string {
	removeLine := `umask 077; f=/etc/dropbear/authorized_keys; [ -f "$f" ] && { grep -vxF "` + publicLine +
		`" "$f" > "$f.om"; cat "$f.om" > "$f"; rm -f "$f.om"; }`
	return []string{
		"uci set network.lan.proto='static'",
		"uci set network.lan.ipaddr='" + freshDeviceAddress + "'",
		"uci set network.lan.netmask='255.255.255.0'",
		"uci set network.lan.ip6assign='60'",
		"uci -q delete network.lan.hostname",
		"uci -q delete dhcp.lan.ignore",
		"uci -q delete dhcp.lan.dhcpv6",
		"uci -q delete dhcp.lan.ra",
		"uci -q delete dhcp.lan.ndp",
		removeLine,
		"uci commit dhcp",
		"uci commit network",
		"(sleep 2; /etc/init.d/odhcpd restart; /etc/init.d/network restart) >/dev/null 2>&1 &",
	}
}
