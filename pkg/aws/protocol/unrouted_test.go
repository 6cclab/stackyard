package protocol

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNotEmulated(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /things/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "gone" {
			http.NotFound(w, r)
		}
	})
	h := NotEmulated("things", mux, RestJSONError)
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/things/a", 200},
		{"GET", "/things/gone", 404}, // the service's own 404 stays
		{"GET", "/others", 501},
		{"DELETE", "/things/a", 501}, // the path exists, the operation doesn't
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
		if tc.want == 501 && !strings.Contains(w.Body.String(), "things "+tc.method+" "+tc.path) {
			t.Errorf("%s %s: %s doesn't name the call", tc.method, tc.path, w.Body)
		}
	}
}
