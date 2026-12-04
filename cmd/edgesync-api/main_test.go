package main

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

func TestAdminVerifierRequiresKeycloakAccessToken(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var issuer string
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": issuer, "jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{
			Key: &key.PublicKey, KeyID: "synthetic", Algorithm: "RS256", Use: "sig",
		}}})
	})
	host := httptest.NewServer(mux)
	defer host.Close()
	issuer = host.URL
	t.Setenv("EDGESYNC_OIDC_ISSUER", issuer)
	t.Setenv("EDGESYNC_OIDC_AUDIENCE", "edgesync-test")
	verify, err := adminVerifier(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "synthetic"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		label, tokenType, audience string
		allowed                    bool
	}{
		{"verified access token", "Bearer", "edgesync-test", true},
		{"ID token", "ID", "edgesync-test", false},
		{"other audience", "Bearer", "other-api", false},
	} {
		t.Run(test.label, func(t *testing.T) {
			raw, err := jwt.Signed(signer).Claims(jwt.Claims{
				Issuer: issuer, Subject: "synthetic-admin", Audience: jwt.Audience{test.audience},
				Expiry: jwt.NewNumericDate(time.Now().Add(time.Minute)),
			}).Claims(map[string]any{"typ": test.tokenType}).Serialize()
			if err != nil {
				t.Fatal(err)
			}
			identity, err := verify(t.Context(), raw)
			if (err == nil) != test.allowed {
				t.Fatalf("verification: %v", err)
			}
			if test.allowed && (identity.Issuer != issuer || identity.Subject != "synthetic-admin") {
				t.Fatalf("identity: %+v", identity)
			}
		})
	}
}
