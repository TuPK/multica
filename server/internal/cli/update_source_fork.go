package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Delegora publishes its own release manifest next to the CLI archives on the
// download server. The CLI reads it instead of the upstream GitHub release
// API, so an update always comes from the server this fork ships to.
//
// Hooks in update.go: FetchLatestRelease and fetchReleaseByTag use this source
// when DELEGORA_RELEASE_API_BASE_URL is unset. Setting it keeps the mirror
// behaviour and its tests.

const (
	delegoraDownloadBaseURL    = "https://delegora.io.vn/downloads"
	delegoraDownloadBaseURLEnv = "DELEGORA_DOWNLOAD_BASE_URL"
	delegoraManifestName       = "version.json"
)

// delegoraManifest is the version.json the download server publishes
// (scripts/build-daemon-clients.sh writes it).
type delegoraManifest struct {
	Version string                 `json:"version"`
	Files   []delegoraManifestFile `json:"files"`
}

type delegoraManifestFile struct {
	Name   string `json:"name"`
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	SHA256 string `json:"sha256"`
}

func delegoraDownloadBase() string {
	if value := strings.TrimRight(strings.TrimSpace(os.Getenv(delegoraDownloadBaseURLEnv)), "/"); value != "" {
		return value
	}
	return delegoraDownloadBaseURL
}

// usesDelegoraDownloads reports whether release lookups go to the Delegora
// download server rather than a configured GitHub-compatible mirror.
func usesDelegoraDownloads() bool {
	return strings.TrimSpace(os.Getenv(releaseAPIBaseURLEnv)) == ""
}

// fetchDelegoraRelease reads version.json and describes it as a GitHub-style
// release: tag "v"+version, with one asset per archive plus checksums.txt, each
// pointing at the download server.
func fetchDelegoraRelease() (*GitHubRelease, error) {
	base := delegoraDownloadBase()
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(base + "/" + delegoraManifestName)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("version manifest returned %d", resp.StatusCode)
	}

	var manifest delegoraManifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&manifest); err != nil {
		return nil, fmt.Errorf("decode version manifest: %w", err)
	}
	if !IsReleaseVersion(manifest.Version) {
		return nil, fmt.Errorf("version manifest has no release version (got %q)", manifest.Version)
	}
	if len(manifest.Files) == 0 {
		return nil, fmt.Errorf("version manifest lists no files")
	}

	release := &GitHubRelease{TagName: "v" + strings.TrimPrefix(manifest.Version, "v"), HTMLURL: base}
	for _, file := range manifest.Files {
		if file.Name == "" || strings.Contains(file.Name, "/") {
			return nil, fmt.Errorf("version manifest has an invalid file name %q", file.Name)
		}
		release.Assets = append(release.Assets, GitHubReleaseAsset{
			Name:               file.Name,
			BrowserDownloadURL: base + "/" + file.Name,
		})
	}
	release.Assets = append(release.Assets, GitHubReleaseAsset{
		Name:               ChecksumManifestName,
		BrowserDownloadURL: base + "/" + ChecksumManifestName,
	})
	return release, nil
}

// fetchDelegoraReleaseByTag returns the Delegora release only when it is the
// one asked for. Older versions are not served from the download server.
func fetchDelegoraReleaseByTag(tag string) (*GitHubRelease, error) {
	release, err := fetchDelegoraRelease()
	if err != nil {
		return nil, err
	}
	if release.TagName != normalizeReleaseTag(tag) {
		return nil, fmt.Errorf("download server offers %s, not %s", release.TagName, normalizeReleaseTag(tag))
	}
	return release, nil
}
