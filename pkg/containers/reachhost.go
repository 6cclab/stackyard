package containers

import (
	"net/url"
	"regexp"
)

// ReachHost changes a stack's own address in the values of a container's
// environment, such as a queue URL, to the one the container reaches it at.
// endpoint is the stack's URL on this machine. In a container, localhost is
// the container itself.
func ReachHost(env map[string]string, endpoint string) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Port() == "" {
		return
	}
	local := regexp.MustCompile(`\b(https?://)(?:localhost|127\.0\.0\.1|\[::1\]):` + u.Port() + `\b`)
	for k, v := range env {
		env[k] = local.ReplaceAllString(v, "${1}host.docker.internal:"+u.Port())
	}
}
