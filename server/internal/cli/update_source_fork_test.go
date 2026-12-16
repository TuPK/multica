package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// serveDownloads serves a download directory: version.json, checksums.txt and
// the given archive files. Points DELEGORA_DOWNLOAD_BASE_URL at it.
func serveDownloads(t *testing.T, files map[string]string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path[1:]]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	t.Setenv(releaseAPIBaseURLEnv, "")
	t.Setenv(delegoraDownloadBaseURLEnv, server.URL)
	return server
}

func versionJSON(version, name string) string {
	return fmt.Sprintf(`{"version":%q,"files":[{"name":%q,"os":"linux","arch":"amd64","sha256":"00"}]}`, version, name)
}

func TestFetchLatestReleaseReadsVersionJSON(t *testing.T) {
	const name = "delegora-cli-linux-amd64.tar.gz"
	serveDownloads(t, map[string]string{"version.json": versionJSON("1.261216.54", name)})

	release, err := FetchLatestRelease()
	if err != nil {
		t.Fatalf("FetchLatestRelease: %v", err)
	}
	if release.TagName != "v1.261216.54" {
		t.Fatalf("tag = %q, want v1.261216.54", release.TagName)
	}
	var found bool
	for _, asset := range release.Assets {
		if asset.Name == name {
			found = true
			if filepath.Base(asset.BrowserDownloadURL) != name {
				t.Fatalf("download URL = %q, want it to end in %q", asset.BrowserDownloadURL, name)
			}
		}
	}
	if !found {
		t.Fatalf("assets %+v do not include %q", release.Assets, name)
	}
}

func TestFetchReleaseByTagRejectsOtherVersion(t *testing.T) {
	serveDownloads(t, map[string]string{"version.json": versionJSON("1.261216.54", "delegora-cli-linux-amd64.tar.gz")})

	if _, err := fetchReleaseByTag("v1.261215.1"); err == nil {
		t.Fatal("expected an error for a version the server does not offer")
	}
	if _, err := fetchReleaseByTag("v1.261216.54"); err != nil {
		t.Fatalf("offered version: %v", err)
	}
}

func TestFetchDelegoraReleaseBadInput(t *testing.T) {
	cases := map[string]string{
		"truncated json":      `{"version":"1.261216.54","files":[`,
		"empty files":         `{"version":"1.261216.54","files":[]}`,
		"non-release version": versionJSON("dev", "delegora-cli-linux-amd64.tar.gz"),
		"empty file name":     `{"version":"1.261216.54","files":[{"name":"","os":"linux","arch":"amd64","sha256":"00"}]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			serveDownloads(t, map[string]string{"version.json": body})
			if _, err := FetchLatestRelease(); err == nil {
				t.Fatal("expected an error")
			}
		})
	}

	t.Run("404 when the manifest is missing", func(t *testing.T) {
		serveDownloads(t, map[string]string{})
		if _, err := FetchLatestRelease(); err == nil {
			t.Fatal("expected an error")
		}
	})
}

func TestUpdateViaDownloadRejectsBadChecksum(t *testing.T) {
	goos, goarch := runtime.GOOS, runtime.GOARCH
	ext := releaseArchiveExtension(goos)
	name := fmt.Sprintf("delegora-cli-%s-%s.%s", goos, goarch, ext)

	archive := []byte("not the archive that the checksum describes")
	wrong := sha256.Sum256([]byte("something else"))
	checksums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(wrong[:]), name)
	serveDownloads(t, map[string]string{
		"version.json":  versionJSON("1.261216.54", name),
		"checksums.txt": checksums,
		name:            string(archive),
	})

	exe := filepath.Join(t.TempDir(), "delegora")
	original := []byte("original binary")
	if err := os.WriteFile(exe, original, 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := updateBinaryAt(exe, "1.261216.54", 5*time.Second); err == nil {
		t.Fatal("expected a checksum error")
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, original) {
		t.Fatal("executable was replaced despite a checksum mismatch")
	}
}
