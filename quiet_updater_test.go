package main

import (
	"archive/zip"
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"testing"
)

func TestVerifiedUpdater(t *testing.T) {
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil { t.Fatal(e) }
	der, e := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if e != nil { t.Fatal(e) }
	pub := pem.EncodeToMemory(&pem.Block{Type:"PUBLIC KEY", Bytes:der})
	bin := []byte("updater executable test")
	hash := sha256.Sum256(bin)
	manifest, _ := json.Marshal(map[string]string{"version":quietUpdaterVersion,"updater_sha256":hex.EncodeToString(hash[:])})
	digest := sha256.Sum256(manifest)
	sig, e := rsa.SignPKCS1v15(rand.Reader,key,crypto.SHA256,digest[:])
	if e != nil { t.Fatal(e) }
	archive := func(data []byte, duplicate bool) []byte {
		var b bytes.Buffer
		w := zip.NewWriter(&b)
		for i:=0; i<1 || (duplicate && i<2); i++ {
			f,e := w.Create("Hub-Setup/hub-updater")
			if e != nil { t.Fatal(e) }
			if _, e = f.Write(data); e != nil { t.Fatal(e) }
		}
		if e := w.Close(); e != nil { t.Fatal(e) }
		return b.Bytes()
	}
	good := archive(bin,false)
	got,e := verifiedUpdater(pub,manifest,sig,good)
	if e != nil || !bytes.Equal(got,bin) { t.Fatal(e) }
	if _,e := verifiedUpdater(pub,manifest,sig,archive([]byte("tampered"),false)); e == nil { t.Fatal("accepted altered binary") }
	if _,e := verifiedUpdater(pub,manifest,sig,archive(bin,true)); e == nil { t.Fatal("accepted duplicate archive member") }
	badSig := append([]byte(nil),sig...)
	badSig[0] ^= 1
	if _,e := verifiedUpdater(pub,manifest,badSig,good); e == nil { t.Fatal("accepted invalid signature") }
	other,_ := json.Marshal(map[string]string{"version":"1.2.6","updater_sha256":hex.EncodeToString(hash[:])})
	d := sha256.Sum256(other)
	otherSig,e := rsa.SignPKCS1v15(rand.Reader,key,crypto.SHA256,d[:])
	if e != nil { t.Fatal(e) }
	if _,e := verifiedUpdater(pub,other,otherSig,good); e == nil { t.Fatal("accepted wrong release version") }
}
