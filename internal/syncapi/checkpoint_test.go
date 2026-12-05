package syncapi

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestCompactCheckpointCompatibility(t *testing.T) {
	server := &Server{key: []byte("synthetic-checkpoint-key-for-tests")}
	caller := device{tenant: uuid.New(), id: uuid.New()}
	scope := scopeRequest{Scope: uuid.New(), Epoch: "9223372036854775807"}
	const position int64 = 9223372036854775807
	compact := server.checkpoint(caller, scope, position)
	legacy := server.sign(cursor{
		Kind: "checkpoint", Tenant: caller.tenant, Device: caller.id, Scope: scope.Scope, Epoch: scope.Epoch, Position: position,
	})
	if len(compact) >= len(legacy) {
		t.Fatalf("compact length %d, legacy length %d", len(compact), len(legacy))
	}
	for name, signed := range map[string]string{"compact": compact, "legacy": legacy} {
		t.Run(name, func(t *testing.T) {
			token, err := server.decodeCursor(signed, "checkpoint", caller)
			if err != nil || token.Tenant != caller.tenant || token.Device != caller.id ||
				token.Scope != scope.Scope || token.Epoch != scope.Epoch || token.Position != position {
				t.Fatalf("unexpected checkpoint: %+v, %v", token, err)
			}
			if _, err := server.decodeCursor(signed, "snapshot", caller); err == nil {
				t.Fatal("checkpoint accepted as snapshot cursor")
			}
			for _, other := range []device{{tenant: caller.tenant, id: uuid.New()}, {tenant: uuid.New(), id: caller.id}} {
				if _, err := server.decodeCursor(signed, "checkpoint", other); err == nil {
					t.Fatal("checkpoint accepted for a different identity")
				}
			}
		})
	}
	body, tag, _ := strings.Cut(compact, ".")
	decoded, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		t.Fatal(err)
	}
	decoded[49] ^= 1
	tampered := base64.RawURLEncoding.EncodeToString(decoded) + "." + tag
	if _, err := server.decodeCursor(tampered, "checkpoint", caller); err == nil {
		t.Fatal("tampered checkpoint accepted")
	}
}
