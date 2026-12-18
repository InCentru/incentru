// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// install.sh checks a release with the key it carries, so that key must be a release key.
func TestInstallScriptTrustsAReleaseKey(t *testing.T) {
	script, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(script, []byte("-----BEGIN PUBLIC KEY-----"))
	if at < 0 {
		t.Fatal("install.sh carries no public key")
	}
	block, _ := pem.Decode(script[at:])
	if block == nil {
		t.Fatal("install.sh's public key is not PEM")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	pub, ok := parsed.(ed25519.PublicKey)
	if !ok {
		t.Fatalf("install.sh's key is a %T, not Ed25519", parsed)
	}
	keys, err := ParseKeys(releaseKeys)
	if err != nil {
		t.Fatal(err)
	}
	if k, ok := keys[KeyID(pub)]; !ok || !k.Equal(pub) {
		t.Fatalf("install.sh's key %s is not in release_keys.json", KeyID(pub))
	}
}

// fakeRelease writes a release into a directory and serves it. The files are stubs that are
// shell scripts; the manifests are signed with a key made for the test.
type fakeRelease struct {
	url, dir, key string
}

func newFakeRelease(t *testing.T, trayHash string, desktop bool) fakeRelease {
	t.Helper()
	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skip("install.sh is checked on Linux")
	}
	if os.Getuid() == 0 {
		t.Skip("the app is not installed as root")
	}
	for _, tool := range []string{"openssl", "sh", "sha256sum"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is missing", tool)
		}
	}
	if _, err := exec.LookPath("curl"); err != nil {
		if _, err := exec.LookPath("wget"); err != nil {
			t.Skip("neither curl nor wget is here")
		}
	}
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "key.pem")
	pubFile := filepath.Join(dir, "pub.pem")
	if out, err := exec.Command("openssl", "genpkey", "-algorithm", "ed25519", "-out", keyFile).CombinedOutput(); err != nil {
		t.Skipf("openssl cannot make an Ed25519 key: %s", out)
	}
	if out, err := exec.Command("openssl", "pkey", "-in", keyFile, "-pubout", "-out", pubFile).CombinedOutput(); err != nil {
		t.Skipf("openssl: %s", out)
	}
	if out, err := exec.Command("openssl", "pkeyutl", "-help").CombinedOutput(); !strings.Contains(string(out), "rawin") {
		t.Skipf("openssl has no -rawin: %s (%v)", out, err)
	}
	pub, err := os.ReadFile(pubFile)
	if err != nil {
		t.Fatal(err)
	}

	web := filepath.Join(dir, "web")
	if err := os.Mkdir(web, 0o755); err != nil {
		t.Fatal(err)
	}
	arch := runtime.GOARCH
	main := "incentru_linux_" + arch
	tray := "incentru-tray_linux_" + arch
	files := map[string]string{
		main: "#!/bin/sh\nif [ \"$1\" = version ]; then echo 'incentru test'; fi\nexit 0\n",
		tray: "#!/bin/sh\nif [ \"$1\" = --check ]; then exit 0; fi\necho started >\"$TRAY_MARK\"\n",
	}
	sum := func(content string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(content))) }
	var sums strings.Builder
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(web, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&sums, "%s  %s\n", sum(content), name)
	}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(web, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("checksums.txt", sums.String())
	manifest := func(name, hash string) string {
		return fmt.Sprintf("{\n  \"files\": [\n    {\n      \"name\": \"%s\",\n      \"sha256\": \"%s\",\n      \"size\": 1\n    }\n  ]\n}\n", name, hash)
	}
	sign := func(manifestName, sigName, schema, content string) {
		write(manifestName, content)
		signed := filepath.Join(dir, "signed")
		if err := os.WriteFile(signed, []byte(schema+"\n"+content), 0o644); err != nil {
			t.Fatal(err)
		}
		raw := filepath.Join(dir, "raw")
		if out, err := exec.Command("openssl", "pkeyutl", "-sign", "-inkey", keyFile, "-rawin", "-in", signed, "-out", raw).CombinedOutput(); err != nil {
			t.Skipf("openssl cannot sign: %s", out)
		}
		b64, err := exec.Command("openssl", "base64", "-A", "-in", raw).Output()
		if err != nil {
			t.Fatal(err)
		}
		write(sigName, fmt.Sprintf("{\"key_id\": \"test\", \"signature\": \"%s\"}\n", b64))
	}
	sign("manifest.json", "manifest.sig", Schema, manifest(main, sum(files[main])))
	if desktop {
		if trayHash == "" {
			trayHash = sum(files[tray])
		}
		sign("desktop-manifest.json", "desktop-manifest.sig", DesktopSchema, manifest(tray, trayHash))
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(web)))
	t.Cleanup(srv.Close)
	return fakeRelease{url: srv.URL, dir: dir, key: string(pub)}
}

// run runs install.sh against the release, with a display when display is set, and returns
// the install directory, the file the app writes when it starts, and the script's output.
func (r fakeRelease) run(t *testing.T, display string) (installDir, mark, output string) {
	t.Helper()
	installDir = filepath.Join(r.dir, "bin")
	mark = filepath.Join(r.dir, "tray-started")
	cmd := exec.Command("sh", "../../install.sh")
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if name == "DISPLAY" || name == "WAYLAND_DISPLAY" || strings.HasPrefix(name, "INCENTRU_") {
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	cmd.Env = append(cmd.Env,
		"HOME="+filepath.Join(r.dir, "home"),
		"INCENTRU_DOWNLOAD_URL="+r.url,
		"INCENTRU_INSTALL_DIR="+installDir,
		"INCENTRU_RELEASE_KEY="+r.key,
		"TRAY_MARK="+mark,
	)
	if display != "" {
		cmd.Env = append(cmd.Env, "DISPLAY="+display)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install.sh: %v\n%s", err, out)
	}
	return installDir, mark, string(out)
}

func TestInstallScriptInstallsAndStartsTheAppOnADesktop(t *testing.T) {
	r := newFakeRelease(t, "", true)
	dir, mark, out := r.run(t, ":0")
	if !fileThere(filepath.Join(dir, "incentru")) || !fileThere(filepath.Join(dir, "incentru-tray")) {
		t.Fatalf("incentru and incentru-tray should both be installed:\n%s", out)
	}
	for i := 0; i < 100 && !fileThere(mark); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if !fileThere(mark) {
		t.Fatalf("the app was not started:\n%s", out)
	}
}

func TestInstallScriptRefusesAnAppThatTheSignedReleaseDoesNotListWithItsHash(t *testing.T) {
	r := newFakeRelease(t, strings.Repeat("0", 64), true)
	dir, mark, out := r.run(t, ":0")
	if !fileThere(filepath.Join(dir, "incentru")) {
		t.Fatalf("incentru should still be installed:\n%s", out)
	}
	if fileThere(filepath.Join(dir, "incentru-tray")) {
		t.Fatalf("an app that does not match the signed release was installed:\n%s", out)
	}
	time.Sleep(200 * time.Millisecond)
	if fileThere(mark) {
		t.Fatal("the app was started")
	}
}

func TestInstallScriptSkipsTheAppWithoutADesktopManifest(t *testing.T) {
	r := newFakeRelease(t, "", false)
	dir, _, out := r.run(t, ":0")
	if !fileThere(filepath.Join(dir, "incentru")) || fileThere(filepath.Join(dir, "incentru-tray")) {
		t.Fatalf("only incentru should be installed:\n%s", out)
	}
}

func TestInstallScriptLeavesTheAppOutWithoutADisplay(t *testing.T) {
	r := newFakeRelease(t, "", true)
	dir, _, out := r.run(t, "")
	if !fileThere(filepath.Join(dir, "incentru")) || fileThere(filepath.Join(dir, "incentru-tray")) {
		t.Fatalf("only incentru should be installed:\n%s", out)
	}
	if strings.Contains(out, "incentru-tray") {
		t.Fatalf("the app was downloaded without a display:\n%s", out)
	}
}

func fileThere(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
