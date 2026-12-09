package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckInterval(t *testing.T) {
	if checkInterval(false) != 20*time.Minute || checkInterval(true) != 10*time.Second {
		t.Fatal("unexpected update interval")
	}
}

func TestVersion(t *testing.T) {
	a, e := version("1.10.0")
	b, _ := version("1.2.9")
	if e != nil || a <= b {
		t.Fatal(a, b, e)
	}
	for _, s := range []string{"1.2", "v1.2.0", "1.2.0;rm", "1.1000.0"} {
		if _, e := version(s); e == nil {
			t.Fatal(s)
		}
	}
}
func TestSignedManifest(t *testing.T) {
	k, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	p, e := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if e != nil {
		t.Fatal(e)
	}
	pub := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: p})
	bin := []byte("test engine")
	h := sha256.Sum256(bin)
	m := Manifest{"1.2.0", hex.EncodeToString(h[:]), int64(len(bin))}
	b, _ := json.Marshal(m)
	d := sha256.Sum256(b)
	sig, e := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, d[:])
	if e != nil {
		t.Fatal(e)
	}
	got, e := verify(pub, b, sig)
	if e != nil || got != m {
		t.Fatal(got, e)
	}
	b[1] ^= 1
	if _, e = verify(pub, b, sig); e == nil {
		t.Fatal("tampering accepted")
	}
	path := filepath.Join(t.TempDir(), "engine")
	os.WriteFile(path, bin, 0600)
	if e = verifiedFile(path, m); e != nil {
		t.Fatal(e)
	}
	os.WriteFile(path, []byte("bad engine!"), 0600)
	if e = verifiedFile(path, m); e == nil {
		t.Fatal("corruption accepted")
	}
}

func TestFastModeMarker(t *testing.T) {
	old := dir
	dir = t.TempDir()
	defer func() { dir = old }()
	if fastMode() { t.Fatal("default mode must be normal") }
	if err := os.WriteFile(filepath.Join(dir, "fast-check"), []byte("1"), 0600); err != nil { t.Fatal(err) }
	if !fastMode() { t.Fatal("fast mode not enabled") }
}

func TestNativeRepairVersionGate(t *testing.T) {
	for _, c := range []struct{v,cur int64; repair,want bool}{
		{1002008,1002007,false,true},
		{1002008,1002008,true,true},
		{1002008,1002008,false,false},
		{1002007,1002008,true,false},
		{1002007,1002007,true,false},
	} {
		if shouldInstall(c.v,c.cur,c.repair) != c.want { t.Fatalf("unexpected install decision: %+v",c) }
	}
	if _, e := decodeNativeLauncher("not-base64"); e == nil { t.Fatal("accepted invalid base64") }
	if _, e := decodeNativeLauncher("YWJj"); e == nil { t.Fatal("accepted non-Mach-O executable") }
}
