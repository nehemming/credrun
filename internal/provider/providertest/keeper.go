package providertest

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/keeper-security/secrets-manager-go/core"
)

// KeeperRecord is the ID of the record that the Keeper stand-in has. Its title is Database.
const KeeperRecord = "AAAAAAAAAAAAAAAAAAAAAA"

// Keeper stands in for Keeper Secrets Manager:
// https://docs.keeper.io/en/keeperpam/secrets-manager/about/architecture
//
// Keeper describes how its API keeps secrets from everyone else on the way, but not each field.
// So this follows the official SDK, which does the other half of the work in these tests. The
// SDK encrypts each request with a key of its own, and gives a test that key in its context.
type Keeper struct {
	t *testing.T
	// Context is for the SDK.
	Context *core.Context
	// Host is where the user's account is.
	Host string
	// Refuse and Fail are for a request that is refused, and one that does not arrive.
	Refuse bool
	Fail   error

	token     []byte
	appKey    []byte
	publicKey *core.PublicKey
	clientID  string
}

// ServeKeeper starts the stand-in, for an account in the United States.
func ServeKeeper(t *testing.T) *Keeper {
	t.Helper()

	k := &Keeper{
		t: t, Host: "keepersecurity.com",
		token: bytes.Repeat([]byte{1}, 32), appKey: bytes.Repeat([]byte{2}, 32),
	}
	k.Context = &core.Context{Transport: k}

	return k
}

// Token returns the one-time token that Keeper shows, for a region such as US.
func (k *Keeper) Token(region string) string {
	return region + ":" + k.Secret()
}

// Secret returns the part of the token that nobody else may see.
func (k *Keeper) Secret() string {
	return core.BytesToUrlSafeStr(k.token)
}

func (k *Keeper) seal(data, key []byte) []byte {
	sealed, err := core.EncryptAesGcm(data, key)
	if err != nil {
		k.t.Error(err)
	}

	return sealed
}

// RoundTrip implements [http.RoundTripper].
func (k *Keeper) RoundTrip(r *http.Request) (*http.Response, error) {
	if k.Fail != nil {
		return nil, k.Fail
	}

	if r.Method != http.MethodPost || r.URL.String() != "https://"+k.Host+"/api/rest/sm/v1/get_secret" {
		k.t.Errorf("got %s %s", r.Method, r.URL)
	}

	status, body := http.StatusOK, []byte(nil)

	if binding, known := k.check(r); known && !k.Refuse {
		body = k.seal(k.records(binding), k.Context.TransmissionKey.Key)
	} else {
		status, body = http.StatusForbidden, []byte(`{"error": "access_denied", "message": "Unable to validate application access"}`)
	}

	return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

// check finds out who sent a request. The first one binds a device: it has the token's hash and
// the public key that later requests are signed with.
func (k *Keeper) check(r *http.Request) (binding, known bool) {
	sealed, err := io.ReadAll(r.Body)
	if err != nil {
		k.t.Error(err)
	}

	data, err := core.Decrypt(sealed, k.Context.TransmissionKey.Key)
	if err != nil {
		k.t.Error(err)
	}

	var request struct{ ClientID, PublicKey string }
	if err := json.Unmarshal(data, &request); err != nil {
		k.t.Error(err)
	}

	if request.PublicKey != "" {
		hash := core.HmacDigest(k.token, []byte("KEEPER_SECRETS_MANAGER_CLIENT_ID"))
		if request.ClientID != base64.StdEncoding.EncodeToString(hash) {
			return true, false
		}

		point, err := core.EcPublicKeyFromEncodedPoint(core.Base64ToBytes(request.PublicKey))
		if err != nil {
			k.t.Error(err)
		}

		key, isKey := point.(core.PublicKey)
		if !isKey {
			k.t.Errorf("the public key is a %T", point)
		}

		k.publicKey, k.clientID, binding = &key, request.ClientID, true
	}

	if k.publicKey == nil || request.ClientID != k.clientID {
		return binding, false
	}

	signature, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Signature ")
	signed := append(core.Base64ToBytes(r.Header.Get("TransmissionKey")), sealed...)

	return binding, core.Verify(signed, core.Base64ToBytes(signature), k.publicKey) == nil
}

func (k *Keeper) records(binding bool) []byte {
	recordKey := bytes.Repeat([]byte{3}, 32)

	content, err := json.Marshal(map[string]any{
		"title": "Database", "type": "login",
		"fields": []any{
			map[string]any{"type": "password", "value": []string{Password}},
			map[string]any{"type": "url", "value": []string{"one", "two"}},
			map[string]any{"type": "login", "value": []string{}},
		},
		"custom": []any{map[string]any{"type": "text", "label": "region", "value": []string{"eu"}}},
	})
	if err != nil {
		k.t.Error(err)
	}

	answer := map[string]any{"records": []any{map[string]any{
		"recordUid": KeeperRecord, "recordKey": k.seal(recordKey, k.appKey), "data": k.seal(content, recordKey),
	}}}

	if binding {
		answer["encryptedAppKey"] = k.seal(k.appKey, k.token)
	}

	data, err := json.Marshal(answer)
	if err != nil {
		k.t.Error(err)
	}

	return data
}
