package channel

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1" // Required by the WeCom callback signature protocol.
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"sort"
	"strings"
)

var ErrCallback = errors.New("approval: invalid WeCom callback")

type Signature struct {
	Digest, Timestamp, Nonce string
}

// Notification is a signal to re-read the authoritative detail. The caller
// owns durable inbox deduplication and must not authorize from this message.
type Notification struct {
	EventKey   string
	Number     string
	TemplateID string
	CreatedAt  int64
	Change     int
	CommentID  string
}

func (c *Connection) open(sig Signature, encrypted string) ([]byte, error) {
	if encrypted == "" || sig.Nonce == "" || sig.Timestamp == "" {
		return nil, ErrCallback
	}
	provided, err := hex.DecodeString(sig.Digest)
	if err != nil {
		return nil, ErrCallback
	}
	parts := []string{c.callbackToken, sig.Timestamp, sig.Nonce, encrypted}
	sort.Strings(parts)
	expected := sha1.Sum([]byte(strings.Join(parts, "")))
	if subtle.ConstantTimeCompare(provided, expected[:]) != 1 {
		return nil, ErrCallback
	}

	raw, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil || len(raw) == 0 || len(raw)%32 != 0 {
		return nil, ErrCallback
	}
	block, err := aes.NewCipher(c.aesKey)
	if err != nil {
		return nil, ErrCallback
	}
	cipher.NewCBCDecrypter(block, c.aesKey[:aes.BlockSize]).CryptBlocks(raw, raw)
	// WeCom pads to 32 bytes, independent of the 16-byte AES block size.
	pad := int(raw[len(raw)-1])
	if pad < 1 || pad > 32 || !bytes.Equal(raw[len(raw)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) {
		return nil, ErrCallback
	}
	raw = raw[:len(raw)-pad]
	if len(raw) < 20 {
		return nil, ErrCallback
	}
	length := int64(binary.BigEndian.Uint32(raw[16:20]))
	data := raw[20:]
	if length > int64(len(data)) || string(data[length:]) != c.settings.Corp {
		return nil, ErrCallback
	}
	return data[:length], nil
}

func (c *Connection) VerifyURL(sig Signature, echo string) (string, error) {
	plain, err := c.open(sig, echo)
	return string(plain), err
}

func (c *Connection) DecodeNotification(sig Signature, body []byte) (Notification, error) {
	var outer struct {
		XMLName xml.Name `xml:"xml"`
		Encrypt string
	}
	if xml.Unmarshal(body, &outer) != nil {
		return Notification{}, ErrCallback
	}
	plain, err := c.open(sig, outer.Encrypt)
	if err != nil {
		return Notification{}, err
	}
	var event struct {
		XMLName                             xml.Name `xml:"xml"`
		ToUserName, AgentID, MsgType, Event string
		CreateTime                          int64
		ApprovalInfo                        struct {
			SpNoStr, SpNo, TemplateId string
			StatuChangeEvent          int
			Comments                  struct{ CommentId string }
		}
	}
	if xml.Unmarshal(plain, &event) != nil || event.MsgType != "event" || event.Event != "sys_approval_change" ||
		event.ToUserName != c.settings.Corp || event.AgentID != c.settings.Agent {
		return Notification{}, ErrCallback
	}
	info := event.ApprovalInfo
	// SpNoStr identifies newer string-number forms. Legacy messages contain SpNo.
	number := info.SpNoStr
	if number == "" {
		number = info.SpNo
	}
	if number == "" {
		return Notification{}, ErrCallback
	}
	key := sha256.Sum256(plain)
	return Notification{EventKey: hex.EncodeToString(key[:]), Number: number, TemplateID: info.TemplateId, CreatedAt: event.CreateTime, Change: info.StatuChangeEvent, CommentID: info.Comments.CommentId}, nil
}
