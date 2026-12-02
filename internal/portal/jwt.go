// Package portal is happiest-portal (ADR-0014, plan 02 "Portal"): a read-only web page behind Envoy Gateway with
// OIDC (Keycloak realm happiest). It shows a user the Happier pairing links of the own daemon, and an admin the
// status of all users. It needs no rights in Kubernetes.
package portal

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Claims are the fields of the access token that the portal uses.
type Claims struct {
	Issuer   string   `json:"iss"`
	Expiry   int64    `json:"exp"`
	Party    string   `json:"azp"`
	Username string   `json:"preferred_username"`
	Groups   []string `json:"groups"`
}

// Verifier checks access tokens of the realm: RS256 with a key of its JWKS, the issuer, the expiry, the client.
type Verifier struct {
	Issuer   string
	ClientID string // the azp of the token; "" does not check it
	JWKSURL  string
	HTTP     *http.Client
	Now      func() time.Time

	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time
}

func (v *Verifier) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

// Verify gives the claims of a valid token.
func (v *Verifier) Verify(token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("not a JWT")
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := decodePart(parts[0], &hdr); err != nil {
		return nil, fmt.Errorf("header: %w", err)
	}
	if hdr.Alg != "RS256" {
		return nil, fmt.Errorf("algorithm %q not permitted", hdr.Alg)
	}
	key, err := v.key(hdr.Kid)
	if err != nil {
		return nil, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("signature: bad encoding")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig); err != nil {
		return nil, errors.New("signature not valid")
	}
	var c Claims
	if err := decodePart(parts[1], &c); err != nil {
		return nil, fmt.Errorf("claims: %w", err)
	}
	switch {
	case c.Issuer != v.Issuer:
		return nil, fmt.Errorf("issuer %q not permitted", c.Issuer)
	case c.Expiry == 0 || v.now().After(time.Unix(c.Expiry, 0)):
		return nil, errors.New("token expired")
	case v.ClientID != "" && c.Party != v.ClientID:
		return nil, fmt.Errorf("client %q not permitted", c.Party)
	}
	return &c, nil
}

func decodePart(s string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// key gives the key of a kid. An unknown kid fetches the JWKS again (key rotation), at most once a minute.
func (v *Verifier) key(kid string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if k, ok := v.keys[kid]; ok {
		return k, nil
	}
	if !v.fetched.IsZero() && v.now().Sub(v.fetched) < time.Minute {
		return nil, fmt.Errorf("unknown key %q", kid)
	}
	keys, err := v.fetch()
	v.fetched = v.now()
	if err != nil {
		return nil, fmt.Errorf("JWKS: %w", err)
	}
	v.keys = keys
	if k, ok := keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("unknown key %q", kid)
}

func (v *Verifier) fetch() (map[string]*rsa.PublicKey, error) {
	c := v.HTTP
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := c.Get(v.JWKSURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var set struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			Use string `json:"use"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&set); err != nil {
		return nil, err
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" || (k.Use != "" && k.Use != "sig") {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil || len(e) > 4 {
			continue
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	return keys, nil
}
