package service

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"

	"github.com/rendau/spine/internal/domain/oauth/model"
)

const (
	AccessTokenPrefix  = "spo_"
	RefreshTokenPrefix = "spr_"
	CodePrefix         = "spc_"

	tokenRandomBytes = 32

	pkceVerifierMinLen = 43
	pkceVerifierMaxLen = 128
)

var tokenPrefixes = map[string]string{
	model.TokenKindCode:    CodePrefix,
	model.TokenKindAccess:  AccessTokenPrefix,
	model.TokenKindRefresh: RefreshTokenPrefix,
}

func GenerateToken(kind string) (token, hash string, err error) {
	raw := make([]byte, tokenRandomBytes)
	if _, err = rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("rand.Read: %w", err)
	}

	token = tokenPrefixes[kind] + hex.EncodeToString(raw)

	return token, HashToken(token), nil
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func VerifyPKCE(challenge, verifier string) bool {
	if len(verifier) < pkceVerifierMinLen || len(verifier) > pkceVerifierMaxLen {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	expected := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(expected), []byte(challenge)) == 1
}

func RedirectAllowed(allowed []string, uri string) bool {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme == "" || u.Host == "" || u.Fragment != "" || u.User != nil {
		return false
	}

	for _, item := range allowed {
		a, err := url.Parse(strings.TrimSpace(item))
		if err != nil {
			continue
		}
		if !strings.EqualFold(a.Scheme, u.Scheme) || !strings.EqualFold(a.Hostname(), u.Hostname()) {
			continue
		}
		if !isLoopback(a.Hostname()) && a.Port() != u.Port() {
			continue
		}
		if path := strings.TrimSuffix(a.Path, "/"); path != "" && path != u.Path {
			continue
		}
		return true
	}

	return false
}

func SameRedirect(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	if errA != nil || errB != nil {
		return a == b
	}
	if !strings.EqualFold(ua.Scheme, ub.Scheme) || !strings.EqualFold(ua.Hostname(), ub.Hostname()) {
		return false
	}
	if !isLoopback(ua.Hostname()) && ua.Port() != ub.Port() {
		return false
	}
	return strings.TrimSuffix(ua.Path, "/") == strings.TrimSuffix(ub.Path, "/")
}

func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}
