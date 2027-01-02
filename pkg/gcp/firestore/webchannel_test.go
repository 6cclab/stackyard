package firestore

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	pb "cloud.google.com/go/firestore/apiv1/firestorepb"
	"google.golang.org/protobuf/encoding/protojson"
)

const webDatabase = "projects/my-project/databases/(default)"

// webListenBody is a browser's request adding two listeners: target 1002
// uses an automatic index, and target 1004 needs a composite one.
func webListenBody() string {
	target := func(id int, where, orders string) string {
		return fmt.Sprintf(`{"database":%q,"addTarget":{"query":{"structuredQuery":{"from":[{"collectionId":"mentions"}]%s,"orderBy":[%s]},"parent":%q},"targetId":%d}}`,
			webDatabase, where, orders, webDatabase+"/documents/users/bob", id)
	}
	return "headers=X-Goog-Api-Client%3Agl-js&count=2&ofs=0" +
		"&req0___data__=" + url.QueryEscape(target(1002, "", `{"field":{"fieldPath":"createdAt"},"direction":"ASCENDING"}`)) +
		"&req1___data__=" + url.QueryEscape(target(1004, `,"where":{"fieldFilter":{"field":{"fieldPath":"read"},"op":"EQUAL","value":{"booleanValue":false}}}`,
		`{"field":{"fieldPath":"createdAt"},"direction":"DESCENDING"}`))
}

func webRequest(path, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path+"?VER=8&RID=1&database="+url.QueryEscape(webDatabase), strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func TestWebListenChecksIndexes(t *testing.T) {
	for _, skip := range []bool{false, true} {
		e := openWith(t, t.TempDir(), func(o *Options) { o.SkipIndexChecks = skip })
		r := webRequest(webListen, webListenBody())
		if err := e.svc.refuseWebQueries(r); err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(r.Body)
		if skip {
			if string(body) != webListenBody() {
				t.Errorf("changed with the checks off: %s", body)
			}
			continue
		}
		before, after := strings.Split(webListenBody(), "&"), strings.Split(string(body), "&")
		if r.ContentLength != int64(len(body)) || len(after) != len(before) {
			t.Fatalf("sent %d bytes as %d: %s", len(body), r.ContentLength, body)
		}
		for i := range before[:len(before)-1] {
			if after[i] != before[i] {
				t.Errorf("changed %q to %q", before[i], after[i])
			}
		}
		raw, _ := url.QueryUnescape(strings.TrimPrefix(after[len(after)-1], "req1___data__="))
		refused := &pb.ListenRequest{}
		if err := protojson.Unmarshal([]byte(raw), refused); err != nil {
			t.Fatal(err)
		}
		path := refused.GetAddTarget().GetQuery().GetStructuredQuery().GetOrderBy()[0].GetField().GetFieldPath()
		if refused.GetAddTarget().GetTargetId() != 1004 || !strings.HasPrefix(path, refusedField) {
			t.Fatalf("query with no index, as sent on: %s", raw)
		}

		// The answer, as the emulator writes it, arriving in pieces of any size.
		const other = `{"documentChange":{"document":{"fields":{"text":{"stringValue":"héllo 😀 {\"code\":3"}}},"targetIds":[1002]}}`
		cause := `{"code":3,"message":"Invalid property path \"` + path + `\". Unquoted property paths must match regex ([a-zA-Z_][a-zA-Z_0-9]*), and quoted property paths must match regex (` + "`(?:[^`\\\\\\\\]|(?:\\\\\\\\.))+`" + `)"}`
		answer := `[[1,[` + other + `]],[2,[{"targetChange":{"targetChangeType":"REMOVE","targetIds":[1004],"cause":` + cause + `}}]]]`
		if !json.Valid([]byte(answer)) {
			t.Fatalf("the test's answer isn't JSON: %s", answer)
		}
		for name, src := range map[string]io.Reader{"whole": strings.NewReader(answer), "a byte at a time": iotest.OneByteReader(strings.NewReader(answer))} {
			got, err := io.ReadAll(&webRefusals{ReadCloser: io.NopCloser(src)})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(answer) || !strings.Contains(string(got), other) {
				t.Errorf("%s: changed the length or another message: %s", name, got)
			}
			var parts [][2]json.RawMessage
			if err := json.Unmarshal(got, &parts); err != nil {
				t.Fatalf("%s: %v: %s", name, err, got)
			}
			var change []struct {
				TargetChange struct {
					TargetIds []int
					Cause     struct {
						Code    int
						Message string
					}
				}
			}
			if err := json.Unmarshal(parts[1][1], &change); err != nil {
				t.Fatal(err)
			}
			if c := change[0].TargetChange; c.Cause.Code != 9 || c.TargetIds[0] != 1004 || !strings.HasPrefix(c.Cause.Message, "The query requires an index. You can create it here: https://") {
				t.Errorf("%s: refusal: %+v", name, c)
			}
		}
	}
}

// An answer is passed on as it arrives: a listener's stream never ends, so
// holding back a finished message would hide it.
func TestWebRefusalsDoNotWait(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	web := &webRefusals{ReadCloser: r}
	for _, message := range []string{"14\n[[7,[\"noop\"]]]", "9\n[[8,[{}]]]"} {
		go io.WriteString(w, message)
		got := make([]byte, len(message))
		if _, err := io.ReadFull(web, got); err != nil || string(got) != message {
			t.Fatalf("got %q, %v, want %q", got, err, message)
		}
	}
}

// What a browser writes is saved, though nothing but its query string names
// the database.
func TestWebWritesAreSaved(t *testing.T) {
	for path, want := range map[string]bool{webWrite: true, webListen: false} {
		e := openWith(t, t.TempDir(), func(o *Options) { o.ExportDelay = time.Hour })
		h, err := e.svc.Handler()
		if err != nil {
			t.Fatal(err)
		}
		h.ServeHTTP(httptest.NewRecorder(), webRequest(path, "count=0&ofs=0"))
		e.svc.mu.Lock()
		seen, dirty := e.svc.seen[webDatabase], e.svc.dirty[webDatabase]
		e.svc.mu.Unlock()
		if !seen || dirty != want {
			t.Errorf("%s: database known %v, to be saved %v; want true, %v", path, seen, dirty, want)
		}
	}
}
