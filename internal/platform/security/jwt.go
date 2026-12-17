package security

import (
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// AccessClaims is the JWT payload for access tokens. The authenticated
// user id is carried in the standard Subject ("sub") claim and a random
// token identifier in the standard ID ("jti") claim.
type AccessClaims struct {
	jwt.RegisteredClaims
}

// JWTManager issues and validates stateless access tokens. Tokens are
// always signed with HS256; validation explicitly rejects any other
// algorithm (including "none") and, when an audience is configured,
// verifies the "aud" claim.
type JWTManager struct {
	secret   []byte
	issuer   string
	audience string
	ttl      time.Duration
}

// NewJWTManager creates a JWTManager with the given signing secret, issuer,
// and access-token lifetime.
func NewJWTManager(secret, issuer string, accessTTL time.Duration) *JWTManager {
	return &JWTManager{
		secret: []byte(secret),
		issuer: issuer,
		ttl:    accessTTL,
	}
}

// WithAudience configures the expected audience ("aud") claim. Both issued
// tokens and parsed tokens then carry and require this audience. It returns
// the manager so it can be chained after NewJWTManager.
func (m *JWTManager) WithAudience(audience string) *JWTManager {
	m.audience = audience
	return m
}

// IssueAccessToken creates a signed JWT for the given user id with iss,
// sub, aud, exp, iat, and jti claims.
func (m *JWTManager) IssueAccessToken(userID uuid.UUID) (string, error) {
	now := time.Now().UTC()
	claims := AccessClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			Issuer:    m.issuer,
			ID:        uuid.NewString(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(m.ttl)),
		},
	}

	if m.audience != "" {
		claims.Audience = jwt.ClaimStrings{m.audience}
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", fmt.Errorf("security: failed to sign access token: %w", err)
	}
	return signed, nil
}

// ParseAccessToken validates the JWT signature, algorithm, expiration,
// issuer, and (when configured) audience, then returns the authenticated
// user id from the subject claim.
func (m *JWTManager) ParseAccessToken(raw string) (uuid.UUID, error) {
	claims, err := m.ParseAccessClaims(raw)
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.Parse(claims.Subject)
}

// ParseAccessClaims validates access credentials and exposes their expiry to streaming handlers.
func (m *JWTManager) ParseAccessClaims(tokenString string) (*AccessClaims, error) {
	options := []jwt.ParserOption{
		// Only HS256 is accepted; this rejects "alg: none", RS*-style
		// confusion attacks, and any other algorithm before the keyfunc runs.
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(m.issuer),
		jwt.WithExpirationRequired(),
	}
	if m.audience != "" {
		options = append(options, jwt.WithAudience(m.audience))
	}

	token, err := jwt.ParseWithClaims(
		tokenString,
		&AccessClaims{},
		func(t *jwt.Token) (interface{}, error) {
			if t.Method != jwt.SigningMethodHS256 {
				return nil, fmt.Errorf("security: unexpected signing method: %v", t.Header["alg"])
			}
			return m.secret, nil
		},
		options...,
	)
	if err != nil {
		return nil, fmt.Errorf("security: invalid access token: %w", err)
	}

	claims, ok := token.Claims.(*AccessClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("security: invalid access token claims")
	}

	_, err = uuid.Parse(claims.Subject)
	if err != nil {
		return nil, fmt.Errorf("security: invalid subject claim: %w", err)
	}

	return claims, nil
}

// AccessTokenTTL returns the configured access-token lifetime.
func (m *JWTManager) AccessTokenTTL() time.Duration {
	return m.ttl
}
