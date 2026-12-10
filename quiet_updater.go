package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// One-time migration to the quiet updater. The release version is pinned;
// the existing local trust key, not a key from the download, authenticates it.
const quietUpdaterVersion = "1.2.18"
const quietUpdaterMarker = "quiet-updater-v1.2.18"
const updaterMaxBytes = 32 << 20

func verifiedUpdater(pub, manifest, signature, archive []byte) ([]byte, error) {
	block, _ := pem.Decode(pub)
	if block == nil {
		return nil, errors.New("invalid trusted updater key")
	}
	key, e := x509.ParsePKIXPublicKey(block.Bytes)
	if e != nil { return nil, e }
	rsaKey, ok := key.(*rsa.PublicKey)
	if !ok || rsaKey.N.BitLen() < 2048 {
		return nil, errors.New("invalid RSA key")
	}
	sum := sha256.Sum256(manifest)
	if e = rsa.VerifyPKCS1v15(rsaKey, crypto.SHA256, sum[:], signature); e != nil {
		return nil, e
	}
	var m struct {
		Version string `json:"version"`
		Hash string `json:"updater_sha256"`
	}
	if e = json.Unmarshal(manifest, &m); e != nil { return nil, e }
	expected, e := hex.DecodeString(m.Hash)
	if e != nil || len(expected) != sha256.Size || m.Version != quietUpdaterVersion {
		return nil, errors.New("invalid updater manifest")
	}
	z, e := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if e != nil { return nil, e }
	var binary []byte
	for _, member := range z.File {
		if member.Name != "Hub-Setup/hub-updater" { continue }
		if binary != nil || !member.Mode().IsRegular() || member.UncompressedSize64 > updaterMaxBytes {
			return nil, errors.New("invalid updater archive member")
		}
		r, e := member.Open()
		if e != nil { return nil, e }
		binary, e = io.ReadAll(io.LimitReader(r, updaterMaxBytes+1))
		r.Close()
		if e != nil { return nil, e }
		if len(binary) == 0 || len(binary) > updaterMaxBytes {
			return nil, errors.New("invalid updater size")
		}
	}
	sum = sha256.Sum256(binary)
	if len(binary) == 0 || !bytes.Equal(sum[:], expected) {
		return nil, errors.New("updater checksum mismatch")
	}
	return binary, nil
}

func quietFetch(ctx context.Context, address string, limit int64) ([]byte, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if e != nil { return nil, e }
	resp, e := http.DefaultClient.Do(req)
	if e != nil { return nil, e }
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK { return nil, fmt.Errorf("HTTP %d", resp.StatusCode) }
	b, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if e != nil { return nil, e }
	if int64(len(b)) > limit { return nil, errors.New("response too large") }
	return b, nil
}

func quietUpdaterMigration(ctx context.Context) error {
	dir := filepath.Join(base, "updater")
	marker := filepath.Join(dir, quietUpdaterMarker)
	target := filepath.Join(dir, "hub-updater")
	if fileExists(marker) || !fileExists(target) { return nil }
	repoBytes, e := os.ReadFile(filepath.Join(dir, "repo.txt"))
	if e != nil { return e }
	repo := strings.TrimSpace(string(repoBytes))
	if !regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9_.-]+$`).MatchString(repo) {
		return errors.New("invalid repository")
	}
	pub, e := os.ReadFile(filepath.Join(dir, "public.pem"))
	if e != nil { return e }
	root := "https://github.com/" + repo + "/releases/download/v" + quietUpdaterVersion + "/"
	manifest, e := quietFetch(ctx, root+"hub-manifest.json", 8192)
	if e != nil { return e }
	sig, e := quietFetch(ctx, root+"hub-manifest.sig", 8192)
	if e != nil { return e }
	pkg, e := quietFetch(ctx, root+"Hub-Setup.zip", 64<<20)
	if e != nil { return e }
	bin, e := verifiedUpdater(pub, manifest, sig, pkg)
	if e != nil { return e }
	// Acquire the exact same lock as the installed updater before changing it.
	unlock, e := lock("updater/updater", true)
	if e != nil { return e }
	defer unlock()
	if fileExists(marker) { return nil }
	f, e := os.CreateTemp(dir, ".quiet-updater-")
	if e != nil { return e }
	name := f.Name()
	defer os.Remove(name)
	if e = f.Chmod(0700); e == nil { _, e = f.Write(bin) }
	if e == nil { e = f.Sync() }
	closeErr := f.Close()
	if e != nil { return e }
	if closeErr != nil { return closeErr }
	// Sign the already authenticated binary locally for Intel macOS.
	for _, args := range [][]string{{"--force", "--sign", "-", name}, {"--verify", "--strict", name}} {
		if out, e := exec.CommandContext(ctx, "/usr/bin/codesign", args...).CombinedOutput(); e != nil {
			return fmt.Errorf("codesign: %w: %s", e, strings.TrimSpace(string(out)))
		}
	}
	// Keep the old binary intact if staging or signing fails.
	// Rename is atomic; launchd continues to use the unchanged executable path.
	if e = os.Rename(name, target); e != nil { return e }
	return os.WriteFile(marker, []byte(quietUpdaterVersion+"\n"), 0600)
}

func ensureQuietUpdater() {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "amd64" { return }
	dir := filepath.Join(base, "updater")
	for i := 0; i < 10; i++ {
		if fileExists(filepath.Join(dir, quietUpdaterMarker)) || !fileExists(filepath.Join(dir, "hub-updater")) { return }
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		e := quietUpdaterMigration(ctx)
		cancel()
		if e == nil {
			fmt.Fprintln(os.Stderr, "Hub: quiet updater ready")
			return
		}
		// Record only operational errors, never any local user credentials.
		if log, le := os.OpenFile(filepath.Join(dir, "migration.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); le == nil {
			fmt.Fprintf(log, "%s: %v\n", time.Now().Format(time.RFC3339), e)
			log.Close()
		}
		time.Sleep(30*time.Second)
	}
}
