package snap

import (
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"

	"github.com/matrachma/reqbox/internal/model"
)

var (
	pemBoundaryRe = regexp.MustCompile(`-{5}(?:BEGIN|END)[^-\r\n]*-{5}`)
	// encryptedKeyRe matches encrypted PEM keys, even when pasted on one line:
	// PKCS#8 "ENCRYPTED PRIVATE KEY" boundaries and legacy "Proc-Type: 4,ENCRYPTED" headers.
	encryptedKeyRe = regexp.MustCompile(`-{5}BEGIN ENCRYPTED PRIVATE KEY-{5}|Proc-Type:\s*4,\s*ENCRYPTED`)
	whitespaceRe   = regexp.MustCompile(`\s+`)
)

func signAsymmetric(spec model.RequestSpec, ts string) (model.RequestSpec, *model.SignatureTrace, error) {
	key, err := parseRSAPrivateKey(spec.Auth.PrivateKey)
	if err != nil {
		return spec, nil, err
	}

	signed := spec
	stringToSign := signed.Auth.ClientID + "|" + ts
	sum := sha256.Sum256([]byte(stringToSign))

	sigBytes, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return spec, nil, fmt.Errorf("SNAP asymmetric RSA signing failed: %w", err)
	}
	sig := hex.EncodeToString(sigBytes)

	genHeaders := buildHeaders(model.SNAPModeAsymmetric, map[string]string{
		HeaderTimestamp: ts,
		HeaderClientKey: signed.Auth.ClientID,
		HeaderSignature: sig,
	})
	signed.Headers = replaceHeaders(signed.Headers, genHeaders)

	trace := &model.SignatureTrace{
		Mode:             model.SNAPModeAsymmetric,
		Timestamp:        ts,
		StringToSign:     stringToSign,
		GeneratedHeaders: genHeaders,
	}
	return signed, trace, nil
}

// Private key errors are shown to users on small screens, so they say what to
// fix and never include parser internals.
var (
	errKeyEmpty       = errors.New("invalid SNAP private key: it is empty")
	errKeyNotDecoded  = errors.New("invalid SNAP private key: not valid base64 or PEM")
	errKeyWrongFormat = errors.New("invalid SNAP private key: expected an RSA key in PKCS#8 or PKCS#1 (PEM or bare base64)")
	errKeyIsPublic    = errors.New("invalid SNAP private key: this is a public key; paste the RSA private key")
	errKeyEncrypted   = errors.New("invalid SNAP private key: encrypted keys are not supported; export it unencrypted (e.g. openssl pkcs8 -topk8 -nocrypt)")
)

func errKeyNotRSA(kind string) error {
	return fmt.Errorf("invalid SNAP private key: must be RSA, got an %s key", kind)
}

func parseRSAPrivateKey(raw string) (*rsa.PrivateKey, error) {
	if encryptedKeyRe.MatchString(raw) {
		return nil, errKeyEncrypted
	}
	cleaned := pemBoundaryRe.ReplaceAllString(raw, "")
	cleaned = whitespaceRe.ReplaceAllString(cleaned, "")
	if cleaned == "" {
		return nil, errKeyEmpty
	}

	der, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, errKeyNotDecoded
	}

	if parsed, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		rsaKey, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, errKeyNotRSA(keyKind(parsed))
		}
		return rsaKey, nil
	}
	if rsaKey, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return rsaKey, nil
	}
	if _, err := x509.ParseECPrivateKey(der); err == nil {
		return nil, errKeyNotRSA("EC")
	}
	if _, err := x509.ParsePKIXPublicKey(der); err == nil {
		return nil, errKeyIsPublic
	}
	if _, err := x509.ParsePKCS1PublicKey(der); err == nil {
		return nil, errKeyIsPublic
	}
	return nil, errKeyWrongFormat
}

// keyKind names a non-RSA private key type for errKeyNotRSA.
func keyKind(k any) string {
	switch k := k.(type) {
	case *ecdh.PrivateKey:
		if k.Curve() == ecdh.X25519() {
			return "X25519"
		}
		return "EC"
	case *ecdsa.PrivateKey:
		return "EC"
	case ed25519.PrivateKey:
		return "Ed25519"
	default:
		return "unsupported"
	}
}
