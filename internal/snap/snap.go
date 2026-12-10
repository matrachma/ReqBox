// Package snap signs HTTP requests according to Bank Indonesia's SNAP
// (Standar Nasional Open API Pembayaran) specification.
package snap

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/matrachma/reqbox/internal/model"
)

var offsetRe = regexp.MustCompile(`^([+-])(\d{2}):(\d{2})$`)

// SNAP-owned HTTP header names.
const (
	HeaderTimestamp     = "X-TIMESTAMP"
	HeaderClientKey     = "X-CLIENT-KEY"
	HeaderAuthorization = "Authorization"
	HeaderSignature     = "X-SIGNATURE"
)

var ownedHeadersByMode = map[string][]string{
	model.SNAPModeSymmetric:  {HeaderTimestamp, HeaderAuthorization, HeaderSignature},
	model.SNAPModeAsymmetric: {HeaderTimestamp, HeaderClientKey, HeaderSignature},
}

func buildHeaders(mode string, values map[string]string) []model.SignatureHeader {
	names := ownedHeadersByMode[mode]
	out := make([]model.SignatureHeader, 0, len(names))
	for _, name := range names {
		out = append(out, model.SignatureHeader{Name: name, Value: values[name]})
	}
	return out
}

// Sign produces a signed copy of spec (with SNAP headers applied and, in
// symmetric mode, the JSON body compacted) along with its signature trace.
func Sign(spec model.RequestSpec, now time.Time, urlPath string) (model.RequestSpec, *model.SignatureTrace, error) {
	if spec.Auth.Type != model.AuthSNAP {
		return spec, nil, fmt.Errorf("auth type %q is not snap", spec.Auth.Type)
	}
	if urlPath == "" {
		urlPath = "/"
	}
	spec.Auth.Normalize()

	ts, err := formatTimestamp(now, spec.Auth.TimestampOffset)
	if err != nil {
		return spec, nil, err
	}

	switch spec.Auth.Mode {
	case model.SNAPModeSymmetric:
		return signSymmetric(spec, ts, urlPath)
	case model.SNAPModeAsymmetric:
		return signAsymmetric(spec, ts)
	default:
		return spec, nil, fmt.Errorf("unsupported SNAP mode %q", spec.Auth.Mode)
	}
}

// ValidateOffset trims offset, defaults empty values to
// model.DefaultSNAPTimestampOffset, and validates ±HH:MM (00-23 / 00-59).
func ValidateOffset(offset string) (string, error) {
	norm, _, _, _, err := parseOffset(offset)
	return norm, err
}

func parseOffset(offset string) (string, int, int, int, error) {
	offset = strings.TrimSpace(offset)
	if offset == "" {
		offset = model.DefaultSNAPTimestampOffset
	}
	m := offsetRe.FindStringSubmatch(offset)
	if m == nil {
		return "", 0, 0, 0, fmt.Errorf("invalid SNAP timestamp offset %q: expected ±HH:MM", offset)
	}
	hh, err := strconv.Atoi(m[2])
	if err != nil || hh > 23 {
		return "", 0, 0, 0, fmt.Errorf("invalid SNAP timestamp offset %q: hours must be 00-23", offset)
	}
	mm, err := strconv.Atoi(m[3])
	if err != nil || mm > 59 {
		return "", 0, 0, 0, fmt.Errorf("invalid SNAP timestamp offset %q: minutes must be 00-59", offset)
	}
	sign := 1
	if m[1] == "-" {
		sign = -1
	}
	return offset, sign, hh, mm, nil
}

// PlaceholderHeaders returns the SNAP-owned headers with placeholder values for
// code export, using ValidateOffset and falling back to
// model.DefaultSNAPTimestampOffset when templated or invalid. Returns nil for
// unknown modes.
func PlaceholderHeaders(auth model.Auth) []model.SignatureHeader {
	auth.Normalize()
	if len(ownedHeadersByMode[auth.Mode]) == 0 {
		return nil
	}
	offset, err := ValidateOffset(auth.TimestampOffset)
	if err != nil {
		offset = model.DefaultSNAPTimestampOffset
	}
	return buildHeaders(auth.Mode, map[string]string{
		HeaderTimestamp:     "<YYYY-MM-DDTHH:mm:ss" + offset + ">",
		HeaderClientKey:     "<client-id>",
		HeaderAuthorization: "Bearer <access-token>",
		HeaderSignature:     "<snap-signature>",
	})
}

func formatTimestamp(now time.Time, offset string) (string, error) {
	_, sign, hh, mm, err := parseOffset(offset)
	if err != nil {
		return "", err
	}
	zone := time.FixedZone("", sign*(hh*3600+mm*60))
	return now.In(zone).Format("2006-01-02T15:04:05-07:00"), nil
}

func signSymmetric(spec model.RequestSpec, ts, urlPath string) (model.RequestSpec, *model.SignatureTrace, error) {
	signed := spec
	method := strings.ToUpper(strings.TrimSpace(signed.Method))
	if method == "" {
		method = http.MethodGet
	}

	minified, err := minifySymmetricBody(&signed, method)
	if err != nil {
		return spec, nil, err
	}

	sum := sha256.Sum256([]byte(minified))
	bodyHash := hex.EncodeToString(sum[:])

	stringToSign := method + ":" + urlPath + ":" + signed.Auth.AccessToken + ":" + bodyHash + ":" + ts

	mac := hmac.New(sha512.New, []byte(signed.Auth.ClientSecret))
	mac.Write([]byte(stringToSign))
	sig := hex.EncodeToString(mac.Sum(nil))

	genHeaders := buildHeaders(model.SNAPModeSymmetric, map[string]string{
		HeaderTimestamp:     ts,
		HeaderAuthorization: "Bearer " + signed.Auth.AccessToken,
		HeaderSignature:     sig,
	})
	signed.Headers = replaceHeaders(signed.Headers, genHeaders)

	minifiedCopy := minified
	trace := &model.SignatureTrace{
		Mode:             model.SNAPModeSymmetric,
		Timestamp:        ts,
		StringToSign:     stringToSign,
		BodyHash:         bodyHash,
		MinifiedBody:     &minifiedCopy,
		GeneratedHeaders: genHeaders,
		Warnings:         detectForbiddenWarnings(minified),
	}
	return signed, trace, nil
}

func minifySymmetricBody(spec *model.RequestSpec, method string) (string, error) {
	if method == http.MethodHead || spec.Body.Mode == "" || spec.Body.Mode == model.BodyNone {
		return "", nil
	}
	switch spec.Body.Mode {
	case model.BodyJSON, model.BodyRaw:
		if strings.TrimSpace(spec.Body.Raw) == "" {
			spec.Body.Raw = ""
			return "", nil
		}
		var buf bytes.Buffer
		if err := json.Compact(&buf, []byte(spec.Body.Raw)); err != nil {
			return "", fmt.Errorf("SNAP symmetric body must be valid JSON: %w", err)
		}
		minified := buf.String()
		spec.Body.Raw = minified
		return minified, nil
	case model.BodyForm:
		for _, kv := range spec.Body.Form {
			if kv.Enabled && kv.Key != "" {
				return "", errors.New("SNAP symmetric signature does not support form-urlencoded bodies")
			}
		}
		spec.Body = model.Body{Mode: model.BodyNone}
		return "", nil
	case model.BodyMultipart:
		for _, f := range spec.Body.Multipart {
			if f.Enabled && f.Key != "" {
				return "", errors.New("SNAP symmetric signature does not support multipart bodies")
			}
		}
		spec.Body = model.Body{Mode: model.BodyNone}
		return "", nil
	default:
		return "", fmt.Errorf("unsupported body mode %q for SNAP symmetric signing", spec.Body.Mode)
	}
}

// StripHeaderOverrides returns a copy of existing without headers whose
// trimmed name matches any override header name (case-insensitive).
func StripHeaderOverrides(existing []model.KV, overrides []model.SignatureHeader) []model.KV {
	out := make([]model.KV, 0, len(existing))
	for _, h := range existing {
		name := strings.TrimSpace(h.Key)
		overridden := false
		for _, ov := range overrides {
			if strings.EqualFold(name, ov.Name) {
				overridden = true
				break
			}
		}
		if !overridden {
			out = append(out, h)
		}
	}
	return out
}

func replaceHeaders(existing []model.KV, generated []model.SignatureHeader) []model.KV {
	out := StripHeaderOverrides(existing, generated)
	for _, gen := range generated {
		out = append(out, model.KV{
			Key:     gen.Name,
			Value:   gen.Value,
			Enabled: true,
		})
	}
	return out
}
