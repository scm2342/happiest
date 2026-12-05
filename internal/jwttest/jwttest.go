// Package jwttest makes RS256 keys, a JWKS and signed access tokens, for tests only: the unit tests of the
// provisioner and the test issuer of the VM test k3s (cmd/jwt-test-issuer). It is not a part of a product binary.
package jwttest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
)

// Key is an RSA key with its key ID.
type Key struct {
	Kid     string
	Private *rsa.PrivateKey
}

// NewKey makes a 2048-bit key.
func NewKey(kid string) (Key, error) {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	return Key{kid, k}, err
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// Sign gives a JWT with the algorithm RS256.
func (k Key) Sign(claims map[string]any) (string, error) {
	h, err := json.Marshal(map[string]string{"alg": "RS256", "kid": k.Kid, "typ": "JWT"})
	if err != nil {
		return "", err
	}
	c, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	in := b64(h) + "." + b64(c)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k.Private, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return in + "." + b64(sig), nil
}

// JWKS gives the JSON Web Key Set of the public keys.
func JWKS(keys ...Key) ([]byte, error) {
	out := []map[string]string{}
	for _, k := range keys {
		out = append(out, map[string]string{"kid": k.Kid, "kty": "RSA", "use": "sig", "alg": "RS256",
			"n": b64(k.Private.N.Bytes()), "e": b64(big.NewInt(int64(k.Private.E)).Bytes())})
	}
	return json.Marshal(map[string]any{"keys": out})
}

// MarshalPEM gives the private key as PEM (PKCS #8) with the key ID in a header.
func (k Key) MarshalPEM() ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(k.Private)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Headers: map[string]string{"kid": k.Kid}, Bytes: der}), nil
}

// ParsePEM reads a key of MarshalPEM.
func ParsePEM(b []byte) (Key, error) {
	blk, _ := pem.Decode(b)
	if blk == nil {
		return Key{}, errors.New("jwttest: no PEM block")
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		return Key{}, err
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return Key{}, errors.New("jwttest: not an RSA key")
	}
	return Key{blk.Headers["kid"], rk}, nil
}
