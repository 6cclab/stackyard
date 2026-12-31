package gcplocal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// UnroutedIsNotEmulated turns an emulator's 404 for a path it has no method
// for into gcp-local's 501, naming the method and path. The emulators answer
// those with a bare "Not Found"; a missing resource's message names it, and
// stays a 404. Use it as, or in, a ReverseProxy's ModifyResponse.
func UnroutedIsNotEmulated(res *http.Response) error {
	if res.StatusCode != http.StatusNotFound || strings.HasPrefix(res.Header.Get("Content-Type"), "application/grpc") {
		return nil
	}
	const limit = 4 << 10 // a bare "Not Found" is short; longer bodies pass through
	head, err := io.ReadAll(io.LimitReader(res.Body, limit))
	if err != nil {
		return err
	}
	if !bareNotFound(head) {
		res.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(head), res.Body), res.Body}
		return nil
	}
	res.Body.Close()
	body, err := json.Marshal(map[string]any{"error": map[string]any{
		"code": http.StatusNotImplemented, "status": "UNIMPLEMENTED",
		"message": fmt.Sprintf("gcp-local doesn't emulate %s %s.", res.Request.Method, res.Request.URL.Path),
	}})
	if err != nil {
		return err
	}
	res.StatusCode, res.Status = http.StatusNotImplemented, ""
	res.Body, res.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	res.Header.Set("Content-Type", "application/json")
	res.Header.Set("Content-Length", strconv.Itoa(len(body)))
	res.Header.Del("Content-Encoding")
	return nil
}

func bareNotFound(body []byte) bool {
	const bare = "Not Found"
	if string(bytes.TrimSpace(body)) == bare {
		return true
	}
	var e struct {
		Message string `json:"message"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	return json.Unmarshal(body, &e) == nil && (e.Message == bare || e.Error.Message == bare)
}
