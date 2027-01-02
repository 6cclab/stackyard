package iamcheck

import (
	"net"
	"net/http"
	"strings"
)

// A client library in emulator mode sends no credentials, or the emulators'
// "owner" token, and the address it's given is a host and a port. So the host
// says who calls: a Cloud Run or function container gets its service
// account's own name for this machine, and WithCallers reads it back from the
// request's Host header.
const (
	callerDomain = ".caller.gcp-local.internal"
	hostGateway  = "host.docker.internal"
)

func callerHost(email string) string {
	return strings.Replace(email, "@", ".at.", 1) + callerDomain
}

func callerOf(host string) (email string, ok bool) {
	name, ok := strings.CutSuffix(host, callerDomain)
	if !ok {
		return "", false
	}
	account, domain, ok := strings.Cut(name, ".at.")
	return account + "@" + domain, ok && account != "" && domain != ""
}

// CallAs changes the emulator addresses in a container's environment to the
// ones that call as a service account, and returns the host names the
// container has to resolve to this machine.
func CallAs(env map[string]string, email string) (hosts []string) {
	host := callerHost(email)
	for k, v := range env {
		if strings.HasSuffix(k, "_EMULATOR_HOST") && strings.Contains(v, hostGateway+":") {
			env[k] = strings.Replace(v, hostGateway+":", host+":", 1)
			hosts = []string{host}
		}
	}
	return hosts
}

// WithCallers gives the requests that come through a service account's host
// name that account's identity, unless they bring a token of their own.
func WithCallers(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, port, err := net.SplitHostPort(r.Host)
		if err != nil {
			host, port = r.Host, ""
		}
		if email, ok := callerOf(host); ok {
			r = r.Clone(r.Context())
			if r.Host = hostGateway; port != "" {
				r.Host = net.JoinHostPort(hostGateway, port)
			}
			if r.Header.Get("Authorization") == "" || BearerToken(r) == OwnerToken {
				r.Header.Set("Authorization", "Bearer "+shortcutPrefix+"serviceAccount:"+email)
			}
		}
		h.ServeHTTP(w, r)
	})
}
