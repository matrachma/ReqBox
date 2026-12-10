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
	"crypto/x509/pkix"
	"encoding/asn1"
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
	// ecPEMBoundaryRe spots a SEC1 EC key by its PEM label, which is readable
	// even when the body is encrypted.
	ecPEMBoundaryRe = regexp.MustCompile(`-{5}BEGIN EC PRIVATE KEY-{5}`)
	whitespaceRe    = regexp.MustCompile(`\s+`)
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
	errKeyEncrypted   = errors.New("invalid SNAP private key: encrypted keys are not supported; decrypt it first (openssl pkcs8 -topk8 -nocrypt -in key.pem)")
)

func errKeyNotRSA(kind string) error {
	return fmt.Errorf("invalid SNAP private key: must be RSA, got an %s key", kind)
}

func parseRSAPrivateKey(raw string) (*rsa.PrivateKey, error) {
	// Report a wrong key type before encryption, so the user isn't asked to
	// decrypt a key that would be rejected anyway.
	if ecPEMBoundaryRe.MatchString(raw) && encryptedKeyRe.MatchString(raw) {
		return nil, errKeyNotRSA("EC")
	}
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
	if isEncryptedPKCS8(der) {
		return nil, errKeyEncrypted
	}
	return nil, errKeyWrongFormat
}

// Password-based encryption schemes that wrap a PKCS#8 key: the PKCS#5 arc
// (PBES2 and the older PBES1 algorithms) and the PKCS#12 PBE algorithms.
var (
	oidPKCS5PBE  = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5}
	oidPKCS12PBE = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 1}
)

// isEncryptedPKCS8 reports whether der is a PKCS#8 EncryptedPrivateKeyInfo,
// which is what a bare-base64 encrypted key decodes to (no PEM label to match).
func isEncryptedPKCS8(der []byte) bool {
	var info struct {
		Algo          pkix.AlgorithmIdentifier
		EncryptedData []byte
	}
	rest, err := asn1.Unmarshal(der, &info)
	if err != nil || len(rest) != 0 || len(info.EncryptedData) == 0 {
		return false
	}
	oid := info.Algo.Algorithm
	return hasOIDPrefix(oid, oidPKCS5PBE) || hasOIDPrefix(oid, oidPKCS12PBE)
}

func hasOIDPrefix(oid, prefix asn1.ObjectIdentifier) bool {
	return len(oid) == len(prefix)+1 && asn1.ObjectIdentifier(oid[:len(prefix)]).Equal(prefix)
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
