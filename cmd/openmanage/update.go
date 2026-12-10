package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// In-app update (manual only). The server asks GitHub for the latest release when an
// administrator clicks "Check for updates". It never installs anything itself: the Docker
// image cannot replace its own container, and the Windows service runs as NetworkService, which
// cannot run an installer that needs administrator rights. For the Windows installer it
// downloads the setup file, checks its SHA-256 against the release's SHA256SUMS.txt, and hands
// the verified file to the administrator's browser to run (UAC prompt, data kept).
// Targets reachable: api.github.com and github.com release downloads only (https).
const (
	updateRepo        = "NishantJh/OpenManage"
	updateAPIURL      = "https://api.github.com/repos/" + updateRepo + "/releases/latest"
	updateDownloadPre = "https://github.com/" + updateRepo + "/releases/download/"
	updateMaxSetup    = 600 << 20
	updateCheckTTL    = 10 * time.Minute
	updateCheckTO     = 15 * time.Second
	updateFetchTO     = 15 * time.Minute
)

var (
	updateTagRe   = regexp.MustCompile(`^v(\d{1,4})\.(\d{1,4})\.(\d{1,4})$`)
	updateSetupRe = regexp.MustCompile(`^OpenManage-v\d+\.\d+\.\d+-windows-x64-setup\.exe$`)
	updateZipRe   = regexp.MustCompile(`^OpenManage-v\d+\.\d+\.\d+-windows-x64-portable\.zip$`)
	updateSumRe   = regexp.MustCompile(`^([0-9a-fA-F]{64}) [ *](\S+)$`)
)

// updateHTTP only talks to https and refuses redirects off github.com or its release CDN.
var updateHTTP = &http.Client{
	Timeout: 15 * time.Minute,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Scheme != "https" || !updateHostOK(req.URL.Hostname()) {
			return errors.New("redirect refused")
		}
		return nil
	},
}

func updateHostOK(h string) bool {
	return h == "github.com" || h == "api.github.com" || h == "objects.githubusercontent.com" ||
		h == "release-assets.githubusercontent.com" || strings.HasSuffix(h, ".githubusercontent.com")
}

type updateInfo struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"update_available"`
	Kind            string `json:"kind"` // docker | windows-installer | windows-portable | other
	ReleaseURL      string `json:"release_url"`
	PortableURL     string `json:"portable_url,omitempty"`
	CanPrepare      bool   `json:"can_prepare"`
	Command         string `json:"command,omitempty"`
	CheckedAt       string `json:"checked_at"`
}

type updateRelease struct {
	Tag, URL, SetupURL, SetupName, SumsURL, PortableURL string
	At                                                  time.Time
}

var updateCache struct {
	sync.Mutex
	rel updateRelease
}

// parseUpdateTag returns the three numbers of a plain vX.Y.Z tag. Pre-release tags are not offered.
func parseUpdateTag(tag string) ([3]int, bool) {
	m := updateTagRe.FindStringSubmatch(tag)
	if m == nil {
		return [3]int{}, false
	}
	var v [3]int
	for i := 0; i < 3; i++ {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

// updateNewer reports whether latest is newer than current. A dev or unknown current is never "behind".
func updateNewer(current, latest string) bool {
	c, ok := parseUpdateTag(current)
	if !ok {
		return false
	}
	l, ok := parseUpdateTag(latest)
	if !ok {
		return false
	}
	for i := 0; i < 3; i++ {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

// updateKind says how this copy was installed, which decides what the card offers.
func updateKind() string {
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return "docker"
	}
	if runtime.GOOS == "windows" {
		if exe, err := os.Executable(); err == nil {
			if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "unins000.exe")); err == nil {
				return "windows-installer"
			}
		}
		return "windows-portable"
	}
	return "other"
}

var errNoRelease = errors.New("no release found yet")

func fetchLatestRelease(ctx context.Context) (updateRelease, error) {
	ctx, cancel := context.WithTimeout(ctx, updateCheckTO)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, updateAPIURL, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "OpenManage")
	resp, err := updateHTTP.Do(req)
	if err != nil {
		return updateRelease{}, errors.New("could not reach GitHub")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		// No release published yet, or the repository is private: nothing to update to.
		return updateRelease{}, errNoRelease
	}
	if resp.StatusCode != http.StatusOK {
		return updateRelease{}, fmt.Errorf("GitHub answered %d", resp.StatusCode)
	}
	var body struct {
		Tag    string `json:"tag_name"`
		URL    string `json:"html_url"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		return updateRelease{}, errors.New("GitHub sent an unreadable answer")
	}
	if _, ok := parseUpdateTag(body.Tag); !ok {
		return updateRelease{}, errors.New("latest release has an unexpected tag")
	}
	rel := updateRelease{Tag: body.Tag, URL: "https://github.com/" + updateRepo + "/releases/tag/" + body.Tag, At: time.Now()}
	for _, as := range body.Assets {
		if !strings.HasPrefix(as.URL, updateDownloadPre+body.Tag+"/") {
			continue
		}
		switch {
		case updateSetupRe.MatchString(as.Name):
			rel.SetupName, rel.SetupURL = as.Name, as.URL
		case updateZipRe.MatchString(as.Name):
			rel.PortableURL = as.URL
		case as.Name == "SHA256SUMS.txt":
			rel.SumsURL = as.URL
		}
	}
	return rel, nil
}

func cachedRelease(ctx context.Context, force bool) (updateRelease, error) {
	updateCache.Lock()
	defer updateCache.Unlock()
	if !force && updateCache.rel.Tag != "" && time.Since(updateCache.rel.At) < updateCheckTTL {
		return updateCache.rel, nil
	}
	rel, err := fetchLatestRelease(ctx)
	if err != nil {
		return updateRelease{}, err
	}
	updateCache.rel = rel
	return rel, nil
}

func (a *app) getUpdate(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "check_updates") {
		return
	}
	rel, err := cachedRelease(r.Context(), r.URL.Query().Get("refresh") == "1")
	if err != nil {
		if errors.Is(err, errNoRelease) {
			writeError(w, http.StatusNotFound, "No release found yet. There is nothing to update to.")
			return
		}
		writeError(w, http.StatusBadGateway, "Could not check for updates: "+err.Error()+".")
		return
	}
	kind := updateKind()
	info := updateInfo{
		Current: version, Latest: rel.Tag, UpdateAvailable: updateNewer(version, rel.Tag), Kind: kind,
		ReleaseURL: rel.URL, PortableURL: rel.PortableURL, CheckedAt: rel.At.UTC().Format(time.RFC3339),
		CanPrepare: kind == "windows-installer" && rel.SetupURL != "" && rel.SumsURL != "",
	}
	if kind == "docker" {
		info.Command = "docker compose pull app && docker compose up -d app"
	}
	writeJSON(w, http.StatusOK, info)
}

// updateSetupPath is the one file name the server writes and serves.
func updateSetupPath() string { return filepath.Join(dataDir(), "updates", "OpenManage-setup.exe") }

func sumFor(sums io.Reader, name string) (string, bool) {
	sc := bufio.NewScanner(io.LimitReader(sums, 1<<20))
	for sc.Scan() {
		if m := updateSumRe.FindStringSubmatch(strings.TrimSpace(sc.Text())); m != nil && m[2] == name {
			return strings.ToLower(m[1]), true
		}
	}
	return "", false
}

func updateGet(ctx context.Context, url string) (*http.Response, error) {
	if !strings.HasPrefix(url, updateDownloadPre) {
		return nil, errors.New("unexpected download address")
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("User-Agent", "OpenManage")
	resp, err := updateHTTP.Do(req)
	if err != nil {
		return nil, errors.New("download failed")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("download answered %d", resp.StatusCode)
	}
	return resp, nil
}

// prepareUpdate downloads the setup file and keeps it only if its SHA-256 matches SHA256SUMS.txt.
func prepareUpdate(ctx context.Context, rel updateRelease) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, updateFetchTO)
	defer cancel()
	sr, err := updateGet(ctx, rel.SumsURL)
	if err != nil {
		return "", err
	}
	want, ok := sumFor(sr.Body, rel.SetupName)
	sr.Body.Close()
	if !ok {
		return "", errors.New("the release has no checksum for the installer")
	}
	resp, err := updateGet(ctx, rel.SetupURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	dest := updateSetupPath()
	// nosemgrep: rules.go.lang.correctness.permissions.incorrect-default-permission -- a folder needs the execute bit; 0700 is owner only
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return "", errors.New("could not create the updates folder")
	}
	tmp := dest + ".part"
	// #nosec G304 -- fixed file name under the data directory, no user input.
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", errors.New("could not write the installer")
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, updateMaxSetup+1))
	cerr := f.Close()
	if err != nil || cerr != nil || n > updateMaxSetup {
		os.Remove(tmp)
		return "", errors.New("download failed or too large")
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != want {
		os.Remove(tmp)
		return "", errors.New("checksum mismatch, the file was discarded")
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return "", errors.New("could not save the installer")
	}
	return got, nil
}

func (a *app) prepareUpdate(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "prepare_update") {
		return
	}
	if updateKind() != "windows-installer" {
		writeError(w, http.StatusConflict, "In-app download is only for the Windows installer version.")
		return
	}
	rel, err := cachedRelease(r.Context(), false)
	if err != nil || rel.SetupURL == "" || rel.SumsURL == "" {
		writeError(w, http.StatusBadGateway, "The latest release has no installer to download.")
		return
	}
	if !updateNewer(version, rel.Tag) {
		writeError(w, http.StatusConflict, "OpenManage is already up to date.")
		return
	}
	sum, err := prepareUpdate(r.Context(), rel)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Update download failed: "+err.Error()+".")
		return
	}
	if user, ok := r.Context().Value(userContextKey).(authUser); ok {
		a.auditFirstContact(r.Context(), user.ID, "update.prepare", "app", rel.Tag, map[string]any{"version": rel.Tag, "sha256": sum})
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": rel.Tag, "sha256": sum, "file": rel.SetupName})
}

// downloadUpdate serves the checksum-verified setup file kept by prepareUpdate.
func (a *app) downloadUpdate(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "prepare_update") {
		return
	}
	f, err := os.Open(updateSetupPath())
	if err != nil {
		writeError(w, http.StatusNotFound, "No update is ready. Download it first.")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusNotFound, "No update is ready. Download it first.")
		return
	}
	updateCache.Lock()
	name := updateCache.rel.SetupName
	updateCache.Unlock()
	if !updateSetupRe.MatchString(name) {
		name = "OpenManage-setup.exe"
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, st.ModTime(), f)
}
