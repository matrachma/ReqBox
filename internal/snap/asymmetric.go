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
	whitespaceRe  = regexp.MustCompile(`\s+`)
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

	genHeaders := []model.SignatureHeader{
		{Name: "X-TIMESTAMP", Value: ts},
		{Name: "X-CLIENT-KEY", Value: signed.Auth.ClientID},
		{Name: "X-SIGNATURE", Value: sig},
	}
	signed.Headers = replaceHeaders(signed.Headers, genHeaders)

	trace := &model.SignatureTrace{
		Mode:             model.SNAPModeAsymmetric,
		Timestamp:        ts,
		StringToSign:     stringToSign,
		GeneratedHeaders: genHeaders,
	}
	return signed, trace, nil
}

func parseRSAPrivateKey(raw string) (*rsa.PrivateKey, error) {
	cleaned := pemBoundaryRe.ReplaceAllString(raw, "")
	cleaned = whitespaceRe.ReplaceAllString(cleaned, "")
	if cleaned == "" {
		return nil, errors.New("SNAP asymmetric private key is empty")
	}

	der, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, fmt.Errorf("invalid SNAP asymmetric private key base64: %w", err)
	}

	parsed, pkcs8Err := x509.ParsePKCS8PrivateKey(der)
	if pkcs8Err == nil {
		rsaKey, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("SNAP asymmetric private key must be RSA (got %s)", describeKeyType(parsed))
		}
		return rsaKey, nil
	}

	if rsaKey, pkcs1Err := x509.ParsePKCS1PrivateKey(der); pkcs1Err == nil {
		return rsaKey, nil
	}

	if _, ecErr := x509.ParseECPrivateKey(der); ecErr == nil {
		return nil, errors.New("SNAP asymmetric private key must be RSA (got EC private key)")
	}

	if _, pubErr := x509.ParsePKIXPublicKey(der); pubErr == nil {
		return nil, errors.New("SNAP asymmetric key is a public key; expected PKCS#8 or PKCS#1 RSA private key")
	}
	if _, pubErr := x509.ParsePKCS1PublicKey(der); pubErr == nil {
		return nil, errors.New("SNAP asymmetric key is a public key; expected PKCS#8 or PKCS#1 RSA private key")
	}

	return nil, fmt.Errorf("invalid SNAP asymmetric private key (expected PKCS#8 or PKCS#1 RSA private key): %w", pkcs8Err)
}

func describeKeyType(k any) string {
	switch k.(type) {
	case *ecdsa.PrivateKey, *ecdh.PrivateKey:
		return "EC private key"
	case ed25519.PrivateKey:
		return "Ed25519 private key"
	default:
		return fmt.Sprintf("%T", k)
	}
}
