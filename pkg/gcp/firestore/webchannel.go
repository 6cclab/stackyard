package firestore

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	pb "cloud.google.com/go/firestore/apiv1/firestorepb"
	"google.golang.org/protobuf/encoding/protojson"
)

// The Firebase web SDK listens and writes over WebChannel in a browser: the
// page POSTs its messages as form fields, and reads the answers from a GET
// that stays open.
const (
	webListen = "/google.firestore.v1.Firestore/Listen/channel"
	webWrite  = "/google.firestore.v1.Firestore/Write/channel"
)

// webChannelDatabase is the database a WebChannel request names, if it is one.
func webChannelDatabase(r *http.Request) (database string, ok bool) {
	if r.URL.Path != webListen && r.URL.Path != webWrite {
		return "", false
	}
	return databaseOf(r.URL.Query().Get("database")), true
}

// A query that needs a missing index has to be refused inside the channel,
// whose answers the emulator numbers and repeats until the page has them. So
// the emulator does the refusing: the query it gets sorts by a field path it
// rejects, which carries our error. It quotes the path in its own error, and
// webRefusals puts ours in its place.
const refusedField = "stackyard:index:"

// refuseWebQueries replaces the queries in a Listen request that need a
// missing index.
func (s *Service) refuseWebQueries(r *http.Request) error {
	if s.opts.SkipIndexChecks || r.Method != http.MethodPost {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxMessage+1))
	r.Body.Close()
	if err != nil {
		return err
	}
	if len(body) > maxMessage {
		return fmt.Errorf("request exceeds %d bytes", maxMessage)
	}
	fields := strings.Split(string(body), "&")
	for i, field := range fields {
		name, value, _ := strings.Cut(field, "=")
		if !strings.HasSuffix(name, "___data__") { // req0___data__, req1___data__, ...
			continue
		}
		if raw, err := url.QueryUnescape(value); err == nil {
			if refused := s.refusedWebQuery([]byte(raw)); refused != nil {
				fields[i] = name + "=" + url.QueryEscape(string(refused))
			}
		}
	}
	body = []byte(strings.Join(fields, "&"))
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	r.Header.Del("Content-Length")
	return nil
}

// refusedWebQuery is the message to send the emulator in place of one whose
// query needs a missing index, or nil.
func (s *Service) refusedWebQuery(raw []byte) []byte {
	r := &pb.ListenRequest{}
	if (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, r) != nil {
		return nil // for the emulator to judge
	}
	cause := s.refusedTarget(r).GetTargetChange().GetCause()
	if cause == nil {
		return nil
	}
	query := r.GetAddTarget().GetQuery().GetStructuredQuery()
	query.OrderBy = []*pb.StructuredQuery_Order{{
		Field:     &pb.StructuredQuery_FieldReference{FieldPath: refusedField + base64.RawURLEncoding.EncodeToString([]byte(cause.GetMessage()))},
		Direction: pb.StructuredQuery_ASCENDING,
	}}
	query.Where, query.StartAt, query.EndAt = nil, nil, nil
	refused, err := protojson.Marshal(r)
	if err != nil {
		return nil
	}
	return refused
}

const refusalStart = `{"code":3,"message":"Invalid property path \"` + refusedField

var refusal = regexp.MustCompile(regexp.QuoteMeta(refusalStart) + `([A-Za-z0-9_-]+)\\"(?:[^"\\]|\\.)*"\}`)

// webRefusals reads a Listen answer with the emulator's refusals replaced by
// the missing index errors they stand for. Each keeps its length, padded with
// spaces, because the channel counts the characters of every part it sends.
type webRefusals struct {
	io.ReadCloser
	ready, held []byte // to return, and the start of a refusal that isn't all here yet
	err         error
}

func (w *webRefusals) Read(p []byte) (int, error) {
	for len(w.ready) == 0 {
		if w.err != nil {
			return 0, w.err
		}
		part := make([]byte, 32<<10)
		n, err := w.ReadCloser.Read(part)
		w.err = err
		data := refusal.ReplaceAllFunc(append(w.held, part[:n]...), missingIndexCause)
		keep := len(data)
		if err == nil {
			keep = refusalTail(data)
		}
		w.ready, w.held = data[:keep:keep], bytes.Clone(data[keep:])
	}
	n := copy(p, w.ready)
	w.ready = w.ready[n:]
	return n, nil
}

// missingIndexCause turns the emulator's refusal into the error it carries.
func missingIndexCause(found []byte) []byte {
	message, err := base64.RawURLEncoding.DecodeString(string(refusal.FindSubmatch(found)[1]))
	if err != nil {
		return found
	}
	quoted, err := json.Marshal(string(message))
	if err != nil {
		return found
	}
	cause := fmt.Sprintf(`{"code":9,"message":%s`, quoted)
	pad := len(found) - len(cause) - 1
	if pad < 0 { // can't be: the emulator's text holds the message, encoded, and more
		return found
	}
	return []byte(cause + strings.Repeat(" ", pad) + "}")
}

// refusalTail is where an unfinished refusal starts in data, or its length.
func refusalTail(data []byte) int {
	if i := bytes.Index(data, []byte(refusalStart)); i >= 0 {
		return i
	}
	for n := min(len(refusalStart)-1, len(data)); n > 0; n-- {
		if bytes.HasSuffix(data, []byte(refusalStart[:n])) {
			return len(data) - n
		}
	}
	return len(data)
}
