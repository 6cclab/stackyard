package gcplocal

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnroutedIsNotEmulated(t *testing.T) {
	long := `{"message":"` + strings.Repeat("x", 5000) + `"}`
	for _, tc := range []struct {
		name, ctype, body string
		status, want      int
	}{
		{"datastore's plain text", "text/plain", "Not Found\n", 404, 501},
		{"spanner's gateway", "application/json", `{"code":5,"message":"Not Found"}`, 404, 501},
		{"firebase's emulator", "application/json", `{"error":{"code":404,"message":"Not Found"}}`, 404, 501},
		{"a missing resource", "application/json", `{"code":5,"message":"Instance not found: a"}`, 404, 404},
		{"a long body", "application/json", long, 404, 404},
		{"a success", "text/plain", "Not Found", 200, 200},
		{"grpc", "application/grpc", "Not Found", 404, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": {tc.ctype}},
				Body: io.NopCloser(strings.NewReader(tc.body)), Request: httptest.NewRequest("GET", "/v1/projects/p/things", nil)}
			if err := UnroutedIsNotEmulated(res); err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", res.StatusCode, tc.want)
			}
			if tc.want == 501 {
				if !strings.Contains(string(body), "gcp-local doesn't emulate GET /v1/projects/p/things.") {
					t.Errorf("body = %s", body)
				}
			} else if string(body) != tc.body {
				t.Errorf("body changed: %.80s", body)
			}
		})
	}
}
