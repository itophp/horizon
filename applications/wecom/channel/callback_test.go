package channel

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"testing"
)

// Synthetic, deterministic fixtures for the enterprise callback protocol.
func seal(t *testing.T, body, corp string) (Signature, string) {
	t.Helper()
	payload := append([]byte("0123456789abcdef"), make([]byte, 4)...)
	binary.BigEndian.PutUint32(payload[16:], uint32(len(body)))
	payload = append(payload, body...)
	payload = append(payload, corp...)
	n := 32 - len(payload)%32
	payload = append(payload, bytes.Repeat([]byte{byte(n)}, n)...)
	key := bytes.Repeat([]byte("sz"), 16)
	b, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	cipher.NewCBCEncrypter(b, key[:16]).CryptBlocks(payload, payload)
	encrypted := base64.StdEncoding.EncodeToString(payload)
	parts := []string{"callback-sz", "12345", "test", encrypted}
	sort.Strings(parts)
	digest := sha1.Sum([]byte(strings.Join(parts, "")))
	return Signature{Digest: hex.EncodeToString(digest[:]), Timestamp: "12345", Nonce: "test"}, encrypted
}

func TestWeComCallback(t *testing.T) {
	cfg, c := loadConfig(t)
	sig, echo := seal(t, "test-echo", "example-sz")
	if plain, err := c.VerifyURL(sig, echo); err != nil || plain != "test-echo" {
		t.Fatal("verification", err)
	}
	const body = `<xml><ToUserName>example-sz</ToUserName><AgentID>1000011</AgentID><MsgType>event</MsgType><Event>sys_approval_change</Event><CreateTime>12345</CreateTime><ApprovalInfo><SpNo>123</SpNo><SpNoStr>00123</SpNoStr><TemplateId>template-3</TemplateId><StatuChangeEvent>10</StatuChangeEvent><Comments><CommentId>m1</CommentId></Comments></ApprovalInfo></xml>`
	envelope := func(content string) []byte {
		return []byte("<xml><Encrypt><![CDATA[" + content + "]]></Encrypt></xml>")
	}
	digest, content := seal(t, body, "example-sz")
	got, err := c.DecodeNotification(digest, envelope(content))
	if err != nil || got.Number != "00123" || got.TemplateID != "template-3" || got.Change != 10 || got.CommentID != "m1" || got.CreatedAt != 12345 {
		t.Fatalf("callback %+v %v", got, err)
	}
	other, err := cfg.ForCallback("/callbacks/approval/su-wecom")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.DecodeNotification(digest, envelope(content)); !errors.Is(err, ErrCallback) {
		t.Error("wrong connection accepted")
	}
	digest.Nonce = "changed"
	if _, err := c.DecodeNotification(digest, envelope(content)); !errors.Is(err, ErrCallback) {
		t.Error("bad signature accepted")
	}
	for _, tc := range [][2]string{
		{body, "other"},
		{strings.Replace(body, "example-sz", "wrong", 1), "example-sz"},
		{strings.Replace(body, "1000011", "1000012", 1), "example-sz"},
		{strings.Replace(body, "sys_approval_change", "other", 1), "example-sz"},
		{"not xml", "example-sz"},
	} {
		sig, content := seal(t, tc[0], tc[1])
		if _, err := c.DecodeNotification(sig, envelope(content)); !errors.Is(err, ErrCallback) {
			t.Error("unexpected callback accepted")
		}
	}
}
