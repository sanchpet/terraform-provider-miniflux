package provider

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	miniflux "miniflux.app/v2/client"
)

func TestRulesRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name, server, want string
		count              int
	}{
		{"empty", "", "", 0},
		{"one", "EntryTitle=a", "EntryTitle=a", 1},
		{"saved in a browser", "EntryTitle=a\r\nEntryURL=b=c\r\n", "EntryTitle=a\nEntryURL=b=c", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			list := rulesToList(tc.server)
			if got := len(list.Elements()); got != tc.count {
				t.Errorf("got %d rules, want %d", got, tc.count)
			}
			if got := listToRules(list); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveAuth(t *testing.T) {
	str := types.StringValue
	fullEnv := map[string]string{"MINIFLUX_API_KEY": "envkey", "MINIFLUX_USERNAME": "envuser", "MINIFLUX_PASSWORD": "envpass"}
	for _, tc := range []struct {
		name     string
		cfg      providerModel
		env      map[string]string
		key      string
		username string
		password string
		missing  bool
	}{
		{name: "nothing", missing: true},
		{name: "username alone", cfg: providerModel{Username: str("u")}, missing: true},
		{name: "key from config", cfg: providerModel{APIKey: str("k")}, env: fullEnv, key: "k"},
		{name: "key from env wins over basic from env", env: fullEnv, key: "envkey"},
		{name: "basic from config beats a stale key in env", cfg: providerModel{Username: str("u"), Password: str("p")}, env: fullEnv, username: "u", password: "p"},
		{name: "username from config, password from env", cfg: providerModel{Username: str("u")}, env: fullEnv, username: "u", password: "envpass"},
		{name: "basic from env", env: map[string]string{"MINIFLUX_USERNAME": "envuser", "MINIFLUX_PASSWORD": "envpass"}, username: "envuser", password: "envpass"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth := resolveAuth(tc.cfg, func(name string) string { return tc.env[name] })
			if tc.missing {
				if auth != nil {
					t.Fatal("expected no authentication method")
				}
				return
			}
			if auth == nil {
				t.Fatal("expected an authentication method")
			}
			var got *http.Request
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r
				_, _ = w.Write([]byte("{}"))
			}))
			defer server.Close()
			if _, err := miniflux.NewClientWithOptions(server.URL, auth).Me(); err != nil {
				t.Fatal(err)
			}
			username, password, _ := got.BasicAuth()
			if key := got.Header.Get("X-Auth-Token"); key != tc.key || username != tc.username || password != tc.password {
				t.Errorf("sent key=%q basic=%q/%q", key, username, password)
			}
		})
	}
}
