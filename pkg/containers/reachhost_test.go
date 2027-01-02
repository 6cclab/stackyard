package containers

import "testing"

func TestReachHost(t *testing.T) {
	for value, want := range map[string]string{
		"http://localhost:4566/000000000000/jobs":    "http://host.docker.internal:4566/000000000000/jobs",
		"http://127.0.0.1:4566":                      "http://host.docker.internal:4566",
		`{"queue":"http://[::1]:4566/q","n":4566}`:   `{"queue":"http://host.docker.internal:4566/q","n":4566}`,
		"http://localhost:45661/q":                   "http://localhost:45661/q", // another program
		"http://localhost:8080":                      "http://localhost:8080",    // the container's own
		"https://sqs.eu-west-1.amazonaws.com/1/jobs": "https://sqs.eu-west-1.amazonaws.com/1/jobs",
		"localhost:4566/000000000000/us-east-1/chat": "localhost:4566/000000000000/us-east-1/chat", // an image
		"http://host.docker.internal:4566/0/jobs":    "http://host.docker.internal:4566/0/jobs",
	} {
		env := map[string]string{"V": value}
		ReachHost(env, "http://localhost:4566")
		if env["V"] != want {
			t.Errorf("%s: %s, want %s", value, env["V"], want)
		}
	}
	env := map[string]string{"V": "http://localhost/q"}
	ReachHost(env, "")
	if env["V"] != "http://localhost/q" {
		t.Errorf("no endpoint: %s", env["V"])
	}
}
