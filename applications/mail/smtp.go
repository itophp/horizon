package mail

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"log/slog"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func generateBoundary() (string, error) {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", err
	}
	return "=_mail-" + hex.EncodeToString(data[:]), nil
}

func headerSafe(values ...string) bool {
	return !strings.ContainsAny(strings.Join(values, ""), "\r\n\x00")
}

type smtpEndpoint struct {
	Host, Username, Password, TLSMode string
	Port                              int
}

type outboundAttachment struct {
	Filename, MIME string
	Data           []byte
}

type outboundRecipient struct {
	Kind    string
	Address mail.Address
}

func allowedEndpoint(host string, port int, allowed []string) bool {
	target := net.JoinHostPort(strings.ToLower(strings.TrimSpace(host)), strconv.Itoa(port))
	for _, candidate := range allowed {
		if strings.EqualFold(candidate, target) {
			return true
		}
	}
	return false
}

func safeAddress(raw, field string) (string, error) {
	if strings.ContainsAny(raw, "\r\n") {
		return "", contracts.Invalid("mailHeader", field, "")
	}
	address, err := mail.ParseAddress(raw)
	if err != nil || address.Address == "" {
		return "", contracts.Invalid("format", field, "email")
	}
	return address.Address, nil
}

func smtpConnect(ctx context.Context, e smtpEndpoint, allowed []string) (*smtp.Client, error) {
	if !allowedEndpoint(e.Host, e.Port, allowed) {
		return nil, governance.Problem("forbidden")
	}
	if e.TLSMode != "starttls" && e.TLSMode != "tls" {
		return nil, contracts.Invalid("enum", "smtpTls", "starttls, tls")
	}
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", endpoint(e.Host, e.Port))
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(20 * time.Second)
	if value, ok := ctx.Deadline(); ok && value.Before(deadline) {
		deadline = value
	}
	if err = conn.SetDeadline(deadline); err != nil {
		conn.Close()
		return nil, err
	}
	if e.TLSMode == "tls" {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: e.Host, MinVersion: tls.VersionTLS12})
		if err = tlsConn.HandshakeContext(ctx); err != nil {
			conn.Close()
			return nil, err
		}
		conn = tlsConn
	}
	client, err := smtp.NewClient(conn, e.Host)
	if err != nil {
		conn.Close()
		return nil, err
	}
	fail := func(err error) (*smtp.Client, error) { client.Close(); return nil, err }
	if e.TLSMode == "starttls" {
		supported, _ := client.Extension("STARTTLS")
		if !supported {
			return fail(errors.New("smtp_tls_required"))
		}
		if err = client.StartTLS(&tls.Config{ServerName: e.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return fail(err)
		}
	}
	if e.Username != "" {
		if err = client.Auth(smtp.PlainAuth("", e.Username, e.Password, e.Host)); err != nil {
			return fail(err)
		}
	}
	return client, nil
}

func encodeBody(writer *multipart.Writer, contentType, body string) error {
	part, err := writer.CreatePart(map[string][]string{
		"Content-Type":              {contentType + "; charset=UTF-8"},
		"Content-Transfer-Encoding": {"base64"},
	})
	if err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(body))
	for len(encoded) > 76 {
		if _, err = part.Write([]byte(encoded[:76] + "\r\n")); err != nil {
			return err
		}
		encoded = encoded[76:]
	}
	_, err = part.Write([]byte(encoded + "\r\n"))
	return err
}

func writeAlternative(parts *multipart.Writer, textBody, htmlBody string) error {
	boundary, err := generateBoundary()
	if err != nil {
		return err
	}
	alternativePart, err := parts.CreatePart(map[string][]string{
		"Content-Type": {mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": boundary})},
	})
	if err != nil {
		return err
	}
	alternative := multipart.NewWriter(alternativePart)
	if err = alternative.SetBoundary(boundary); err != nil {
		return err
	}
	if err = encodeBody(alternative, "text/plain", textBody); err != nil {
		return err
	}
	if err = encodeBody(alternative, "text/html", htmlBody); err != nil {
		return err
	}
	return alternative.Close()
}

func sendSMTP(ctx context.Context, e smtpEndpoint, allowed []string, from string, recipients []outboundRecipient, subject, textBody, htmlBody, messageID, replyTo string, attachments []outboundAttachment) error {
	if !headerSafe(subject) {
		return contracts.Invalid("mailHeader", "subject", "")
	}
	if !headerSafe(messageID) {
		return contracts.Invalid("mailHeader", "messageId", "")
	}
	if !headerSafe(replyTo) {
		return contracts.Invalid("mailHeader", "replyTo", "")
	}
	sender, err := safeAddress(from, "from")
	if err != nil {
		return err
	}
	envelope := make([]string, 0, len(recipients))
	headerTo := make([]string, 0, len(recipients))
	headerCc := make([]string, 0, len(recipients))
	for _, recipient := range recipients {
		address, err := safeAddress(recipient.Address.Address, "recipients.address")
		if err != nil {
			return err
		}
		envelope = append(envelope, address)
		switch recipient.Kind {
		case "to":
			headerTo = append(headerTo, recipient.Address.String())
		case "cc":
			headerCc = append(headerCc, recipient.Address.String())
		case "bcc":
			// BCC participates in the envelope only and must not leak in headers.
		default:
			return contracts.Invalid("enum", "recipients.kind", "to, cc, bcc")
		}
	}
	if len(envelope) == 0 {
		return contracts.Invalid("minItems", "recipients", "1")
	}
	replyHeader := ""
	if replyTo != "" {
		replyAddress, err := safeAddress(replyTo, "replyTo")
		if err != nil {
			return err
		}
		replyHeader = fmt.Sprintf("Reply-To: %s\r\n", (&mail.Address{Address: replyAddress}).String())
	}
	ccHeader := ""
	if len(headerCc) > 0 {
		ccHeader = fmt.Sprintf("Cc: %s\r\n", strings.Join(headerCc, ", "))
	}
	client, err := smtpConnect(ctx, e, allowed)
	if err != nil {
		return err
	}
	defer client.Close()
	if err = client.Mail(sender); err != nil {
		return err
	}
	for _, recipient := range envelope {
		if err = client.Rcpt(recipient); err != nil {
			return err
		}
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	parts := multipart.NewWriter(writer)
	headers := fmt.Sprintf("From: %s\r\nTo: %s\r\n%sSubject: %s\r\nDate: %s\r\nMessage-ID: <%s@baseline.local>\r\n%sMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=%s\r\n\r\n",
		(&mail.Address{Address: sender}).String(), strings.Join(headerTo, ", "), ccHeader, mime.QEncoding.Encode("utf-8", subject),
		time.Now().Format(time.RFC1123Z), url.QueryEscape(messageID), replyHeader, parts.Boundary())
	if _, err = writer.Write([]byte(headers)); err != nil {
		return err
	}
	if err = writeAlternative(parts, textBody, htmlBody); err != nil {
		return err
	}
	for _, attachment := range attachments {
		asciiName := mime.QEncoding.Encode("utf-8", strings.ReplaceAll(attachment.Filename, `"`, ""))
		part, err := parts.CreatePart(map[string][]string{
			"Content-Type":              {attachment.MIME + `; name="` + asciiName + `"`},
			"Content-Disposition":       {`attachment; filename="` + asciiName + `"`},
			"Content-Transfer-Encoding": {"base64"},
		})
		if err != nil {
			return err
		}
		encoded := base64.StdEncoding.EncodeToString(attachment.Data)
		for len(encoded) > 76 {
			if _, err = part.Write([]byte(encoded[:76] + "\r\n")); err != nil {
				return err
			}
			encoded = encoded[76:]
		}
		if _, err = part.Write([]byte(encoded + "\r\n")); err != nil {
			return err
		}
	}
	if err = parts.Close(); err != nil {
		return err
	}
	return finishSMTP(writer.Close(), client.Quit)
}

var errSMTPDataUnconfirmed = errors.New("smtp DATA result unknown")

// net/smtp closes DATA by reading the server's final 250 reply. Only an
// explicit negative reply establishes that the server rejected the message.
func finishSMTP(dataErr error, quit func() error) error {
	if dataErr != nil {
		var reply *textproto.Error
		if errors.As(dataErr, &reply) && reply.Code >= 400 && reply.Code < 600 {
			return dataErr
		}
		return fmt.Errorf("%w: %w", errSMTPDataUnconfirmed, dataErr)
	}
	if err := quit(); err != nil {
		// The server already accepted the message. Retrying would duplicate it.
		slog.Warn("SMTP session failed to close after message acceptance")
	}
	return nil
}
