package console

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The console reads and edits the Realtime Database and Firestore as their
// owner, so security rules don't stop it; other services get no such header.
func TestProxyReachesTheDatabasesAsOwner(t *testing.T) {
	var got map[string]string = map[string]string{}
	handler := func(name string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got[name] = r.Header.Get("Authorization") + " " + r.URL.RequestURI()
		})
	}
	database, other := httptest.NewServer(handler("database")), httptest.NewServer(handler("other"))
	defer database.Close()
	defer other.Close()
	firestore := httptest.NewServer(handler("firestore"))
	defer firestore.Close()
	c := &Console{URLs: map[string]string{"database": database.URL, "firestore": firestore.URL, "other": other.URL}}
	for _, service := range []string{"database", "firestore", "other"} {
		c.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/_gcp-local/api/v1/proxy/"+service+"/.json?ns=my-project&shallow=true", nil))
	}
	for _, service := range []string{"database", "firestore"} {
		if want := "Bearer owner /.json?ns=my-project&shallow=true"; got[service] != want {
			t.Errorf("%s got %q, want %q", service, got[service], want)
		}
	}
	if want := " /.json?ns=my-project&shallow=true"; got["other"] != want {
		t.Errorf("another service got %q, want %q", got["other"], want)
	}
}
