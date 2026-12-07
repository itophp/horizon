package transport

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"horizon/foundation/system/identity"
)

const signedCapabilityPrefix = "/api/capabilities/signed/"

var subaccountSignatureInput = regexp.MustCompile(`^sig1=\("@method" "@target-uri" "content-digest"\);created=([0-9]{1,12});expires=([0-9]{1,12});keyid="([0-9a-f-]{36})";nonce="([a-zA-Z0-9_-]{16,128})";alg="ed25519"$`)

func subaccountHeader(r *http.Request, name string) string {
	values := r.Header.Values(name)
	if len(values) != 1 {
		return ""
	}
	return values[0]
}

func parseSubaccountSignature(r *http.Request, publicOrigin string, body []byte, now time.Time) (identity.SubaccountProof, bool) {
	input := subaccountHeader(r, "Signature-Input")
	parts := subaccountSignatureInput.FindStringSubmatch(input)
	if parts == nil {
		return identity.SubaccountProof{}, false
	}
	created, _ := strconv.ParseInt(parts[1], 10, 64)
	expires, _ := strconv.ParseInt(parts[2], 10, 64)
	if created > now.Unix() || expires <= now.Unix() || expires-created > int64((5*time.Minute)/time.Second) {
		return identity.SubaccountProof{}, false
	}
	encoded, ok := strings.CutPrefix(subaccountHeader(r, "Signature"), "sig1=:")
	encoded, okEnd := strings.CutSuffix(encoded, ":")
	signature, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if !ok || !okEnd || err != nil || len(signature) != 64 {
		return identity.SubaccountProof{}, false
	}
	digest := sha256.Sum256(body)
	digestHeader := "sha-256=:" + base64.StdEncoding.EncodeToString(digest[:]) + ":"
	if subaccountHeader(r, "Content-Digest") != digestHeader {
		return identity.SubaccountProof{}, false
	}
	origin, err := url.Parse(publicOrigin)
	if err != nil || origin.Host == "" || (origin.Scheme != "https" && origin.Scheme != "http") || !strings.EqualFold(origin.Host, r.Host) {
		return identity.SubaccountProof{}, false
	}
	target := origin.Scheme + "://" + r.Host + r.URL.RequestURI()
	base := `"@method": ` + r.Method + "\n" + `"@target-uri": ` + target + "\n" +
		`"content-digest": ` + digestHeader + "\n" + `"@signature-params": ` + strings.TrimPrefix(input, "sig1=")
	return identity.SubaccountProof{KeyID: parts[3], Nonce: parts[4], Expires: time.Unix(expires, 0), Base: []byte(base), Signature: signature}, true
}

func authenticateSignedCapability(w http.ResponseWriter, r *http.Request, service *identity.Service, publicOrigin string) (*http.Request, bool) {
	mediaType, _, err := mime.ParseMediaType(subaccountHeader(r, "Content-Type"))
	if err != nil || mediaType != "application/json" {
		subaccountRequestProblem(w, http.StatusUnsupportedMediaType, "format", "contentType", "application/json")
		return r, false
	}
	if len(r.Header.Values("Content-Encoding")) != 0 {
		subaccountRequestProblem(w, http.StatusUnsupportedMediaType, "unsupportedEncoding", "contentEncoding", "")
		return r, false
	}
	limited := http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(limited)
	limited.Close()
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			subaccountRequestProblem(w, http.StatusRequestEntityTooLarge, "maxLength", "body", "1048576 bytes")
		} else {
			subaccountRequestProblem(w, http.StatusBadRequest, "readFailed", "body", "")
		}
		return r, false
	}
	proof, valid := parseSubaccountSignature(r, publicOrigin, body, time.Now())
	if !valid {
		deny(w, http.StatusUnauthorized, "unauthenticated")
		return r, false
	}
	principal, err := service.AuthenticateSubaccount(r.Context(), proof)
	if err != nil {
		switch identityStatus(err) {
		case http.StatusUnauthorized:
			deny(w, http.StatusUnauthorized, "unauthenticated")
		case http.StatusForbidden:
			deny(w, http.StatusForbidden, "forbidden")
		default:
			deny(w, http.StatusServiceUnavailable, "unavailable")
		}
		return r, false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return r.WithContext(identity.WithPrincipal(r.Context(), principal)), true
}

func subaccountRequestProblem(w http.ResponseWriter, status int, reason, field, constraint string) {
	issue := responseIssue{Reason: reason, Field: &field}
	if constraint != "" {
		issue.Constraint = &constraint
	}
	writeProblem(w, responseProblem{Code: "invalid", Issue: &issue, status: status})
}
