package service_test

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rendau/spine/internal/domain/oauth/model"
	"github.com/rendau/spine/internal/domain/oauth/service"
)

func TestClientCodecAndPKCEAndRedirects(t *testing.T) {
	codec := service.NewClientCodec("test-jwt-secret")

	orig := &model.Client{
		Name:         "Antigravity",
		RedirectUris: []string{"http://localhost:54123/callback"},
		AuthMethod:   model.ClientAuthNone,
	}
	clientId, err := codec.Encode(orig)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(clientId, "spcl_"))

	decoded, ok := codec.Decode(clientId)
	require.True(t, ok)
	assert.Equal(t, orig, decoded)

	secret := codec.Secret(clientId)
	assert.True(t, codec.VerifySecret(clientId, secret))
	assert.False(t, codec.VerifySecret(clientId, "wrong"))

	otherCodec := service.NewClientCodec("another-secret")
	_, ok = otherCodec.Decode(clientId)
	assert.False(t, ok)

	// PKCE S256
	verifier := strings.Repeat("a", 43)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	assert.True(t, service.VerifyPKCE(challenge, verifier))
	assert.False(t, service.VerifyPKCE(challenge, strings.Repeat("b", 43)))
	assert.False(t, service.VerifyPKCE(challenge, "too-short"))

	// RedirectAllowed
	allowed := []string{
		"https://antigravity.google/oauth-callback",
		"http://localhost",
		"http://127.0.0.1",
	}
	assert.True(t, service.RedirectAllowed(allowed, "http://localhost:49152/oauth/callback"))
	assert.True(t, service.RedirectAllowed(allowed, "http://127.0.0.1:18099/cb"))
	assert.True(t, service.RedirectAllowed(allowed, "https://antigravity.google/oauth-callback"))
	assert.False(t, service.RedirectAllowed(allowed, "https://evil.example.com/callback"))
	assert.False(t, service.RedirectAllowed(allowed, "http://localhost:8080/cb#frag"))

	// SameRedirect ignores loopback port
	assert.True(t, service.SameRedirect("http://localhost:1234/cb", "http://localhost:5678/cb"))
	assert.False(t, service.SameRedirect("https://a.example.com:8443/cb", "https://a.example.com:9443/cb"))
}
