package main

import (
	"context"
	"crypto/rsa"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/MicahParks/jwkset"
	"github.com/golang-jwt/jwt/v5"
)

const (
	jwtAlgorithm = "RS256"
	maxJWKSBytes = 256 << 10
)

type jwtVerifier struct {
	parser *jwt.Parser
	keys   jwkset.Storage
}

type jwtAccessClaims struct {
	jwt.RegisteredClaims
	Scope string `json:"scope"`
}

func newJWTVerifier(ctx context.Context, c config, client *http.Client) (*jwtVerifier, error) {
	bounded := *client
	transport := bounded.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	bounded.Transport = limitedTransport{transport}
	keys, err := jwkset.NewStorageFromHTTP(c.jwksURL, jwkset.HTTPClientStorageOptions{
		Client:          &bounded,
		Ctx:             ctx,
		HTTPTimeout:     2 * time.Second,
		RefreshInterval: time.Minute,
		RefreshErrorHandler: func(context.Context, error) {
			log.Print("JWT signing key refresh failed; retaining cached keys")
		},
	})
	if err != nil {
		return nil, errors.New("could not load JWT signing keys from JWT_JWKS_URL")
	}
	return &jwtVerifier{keys: keys, parser: jwt.NewParser(
		jwt.WithValidMethods([]string{jwtAlgorithm}),
		jwt.WithIssuer(c.issuer), jwt.WithAudience(c.audience), jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(), jwt.WithStrictDecoding(),
	)}, nil
}

func (v *jwtVerifier) verify(ctx context.Context, raw string) error {
	var claims jwtAccessClaims
	_, err := v.parser.ParseWithClaims(raw, &claims, func(token *jwt.Token) (any, error) {
		return v.key(ctx, token)
	})
	if err != nil {
		return errInvalid
	}
	if !hasRequiredScope(claims.Scope) {
		return errScope
	}
	return nil
}

func (v *jwtVerifier) key(ctx context.Context, token *jwt.Token) (*rsa.PublicKey, error) {
	typ, _ := token.Header["typ"].(string)
	kid, _ := token.Header["kid"].(string)
	_, critical := token.Header["crit"]
	if !accessTokenType(typ) || kid == "" || critical {
		return nil, errInvalid
	}
	// Only look up keys in the configured JWKS. JWT header URLs/embedded keys never select a key source.
	key, err := v.keys.KeyRead(ctx, kid)
	if err != nil {
		return nil, errInvalid
	}
	rsaKey, ok := key.Key().(*rsa.PublicKey)
	if !ok || rsaKey.N.BitLen() < 2048 || !allowsVerification(key.Marshal()) {
		return nil, errInvalid
	}
	return rsaKey, nil
}

func accessTokenType(typ string) bool {
	return strings.EqualFold(typ, "at+jwt") || strings.EqualFold(typ, "application/at+jwt")
}

func allowsVerification(key jwkset.JWKMarshal) bool {
	return (key.ALG == "" || key.ALG.String() == jwtAlgorithm) &&
		(key.USE == "" || key.USE == jwkset.UseSig) &&
		(len(key.KEYOPS) == 0 || slices.Contains(key.KEYOPS, jwkset.KeyOpsVerify))
}

type limitedTransport struct{ http.RoundTripper }

func (t limitedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := t.RoundTripper.RoundTrip(r)
	if err == nil {
		res.Body = http.MaxBytesReader(nil, res.Body, maxJWKSBytes)
	}
	return res, err
}
