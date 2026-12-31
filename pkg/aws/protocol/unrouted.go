package protocol

import "net/http"

// NotEmulated serves a REST service's mux and answers a call it has no route
// for with a 501 that names the call. ServeMux's own "404 page not found"
// reads as a missing resource. write is the service's error writer.
func NotEmulated(service string, mux *http.ServeMux, write func(http.ResponseWriter, *Error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern == "" {
			write(w, Errorf(http.StatusNotImplemented, "NotImplemented", "aws-local doesn't emulate %s %s %s yet.", service, r.Method, r.URL.Path))
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// RestJSONError writes a REST-JSON service's error.
func RestJSONError(w http.ResponseWriter, e *Error) { WriteJSONError(w, "application/json", e) }
