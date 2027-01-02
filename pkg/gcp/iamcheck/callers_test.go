package iamcheck

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestCallers(t *testing.T) {
	for _, email := range []string{"web@my-project.iam.gserviceaccount.com", "260383057877-compute@developer.gserviceaccount.com"} {
		env := map[string]string{
			"PUBSUB_EMULATOR_HOST":       "host.docker.internal:9002",
			"STORAGE_EMULATOR_HOST":      "http://host.docker.internal:9001",
			"GCP_LOCAL_RUN_INTERNAL_URL": "http://host.docker.internal:9006/key",
		}
		hosts := CallAs(env, email)
		if len(hosts) != 1 {
			t.Fatalf("hosts %v", hosts)
		}
		want := map[string]string{
			"PUBSUB_EMULATOR_HOST":       hosts[0] + ":9002",
			"STORAGE_EMULATOR_HOST":      "http://" + hosts[0] + ":9001",
			"GCP_LOCAL_RUN_INTERNAL_URL": "http://host.docker.internal:9006/key", // it has a key of its own
		}
		if !maps.Equal(env, want) {
			t.Errorf("env %v, want %v", env, want)
		}

		tokens := NewTokens(nil, nil)
		own := "Bearer gcp-local:user:ana@example.com"
		for _, c := range []struct{ host, auth, member, downstream string }{
			{hosts[0] + ":9002", "", "serviceAccount:" + email, "host.docker.internal:9002"},
			{hosts[0] + ":9002", "Bearer owner", "serviceAccount:" + email, "host.docker.internal:9002"}, // Firestore's Node.js client
			{hosts[0], "", "serviceAccount:" + email, "host.docker.internal"},
			{hosts[0] + ":9002", own, "user:ana@example.com", "host.docker.internal:9002"},
			{"localhost:9002", "", "", "localhost:9002"},
			{"caller.gcp-local.internal:9002", "", "", "caller.gcp-local.internal:9002"},
		} {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Host = c.host
			if c.auth != "" {
				r.Header.Set("Authorization", c.auth)
			}
			WithCallers(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				p, err := tokens.Resolve(BearerToken(r))
				if err != nil || p.Admin || p.Member != c.member || r.Host != c.downstream {
					t.Errorf("%s with %q: %+v, %v, host %s; want %s, host %s", c.host, c.auth, p, err, r.Host, c.member, c.downstream)
				}
			})).ServeHTTP(httptest.NewRecorder(), r)
		}
	}
	if hosts := CallAs(map[string]string{"A": "b"}, "web@p.iam.gserviceaccount.com"); !slices.Equal(hosts, nil) {
		t.Errorf("hosts with no emulator address: %v", hosts)
	}
}
