package transport

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSubaccountSignatureBindsRequest(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	origin := "https://api.example.test"
	target := origin + "/api/capabilities/signed/example.record.create?q=a%2Fb"
	body := []byte(`{"version":"1.0.0","input":{"title":"example"}}`)
	keyID := "419a8d23-44d4-4639-9c17-52d5ef40d929"
	params := fmt.Sprintf(`("@method" "@target-uri" "content-digest");created=%d;expires=%d;keyid="%s";nonce="nonce_for_this_call";alg="ed25519"`, now.Unix(), now.Add(time.Minute).Unix(), keyID)
	sum := sha256.Sum256(body)
	digest := "sha-256=:" + base64.StdEncoding.EncodeToString(sum[:]) + ":"
	request := func() *http.Request {
		r := httptest.NewRequest("POST", target, nil)
		base := fmt.Sprintf("\"@method\": POST\n\"@target-uri\": %s\n\"content-digest\": %s\n\"@signature-params\": %s", target, digest, params)
		r.Header.Set("Signature-Input", "sig1="+params)
		r.Header.Set("Content-Digest", digest)
		r.Header.Set("Signature", "sig1=:"+base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(base)))+":")
		return r
	}
	proof, ok := parseSubaccountSignature(request(), origin, body, now)
	if !ok || proof.KeyID != keyID || !ed25519.Verify(pub, proof.Base, proof.Signature) {
		t.Fatal("valid canonical request rejected")
	}
	if _, ok := parseSubaccountSignature(request(), origin, []byte(`{"input":{}}`), now); ok {
		t.Fatal("changed body matched the signed digest")
	}
	r := request()
	r.URL.RawQuery = "q=a/b"
	proof, ok = parseSubaccountSignature(r, origin, body, now)
	if ok && ed25519.Verify(pub, proof.Base, proof.Signature) {
		t.Fatal("changing the target URI preserved signature validity")
	}
	if _, ok = parseSubaccountSignature(request(), origin, body, now.Add(time.Minute)); ok {
		t.Fatal("expired signature accepted")
	}
	r = request()
	r.Header.Add("Signature-Input", r.Header.Get("Signature-Input"))
	if _, ok = parseSubaccountSignature(r, origin, body, now); ok {
		t.Fatal("ambiguous signature input accepted")
	}
	r = request()
	r.Header.Set("Signature-Input", strings.ReplaceAll(r.Header.Get("Signature-Input"), "ed25519", "hmac-sha256"))
	if _, ok = parseSubaccountSignature(r, origin, body, now); ok {
		t.Fatal("unregistered algorithm accepted")
	}
}
