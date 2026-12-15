package main

import (
	"strings"
	"testing"
)

// The page for people is served at https://os.<domain> and calls the sign-in
// node from the browser, so the sign-in node must allow that one origin.
func TestTheSignInNodeAllowsThePage(t *testing.T) {
	s, err := parseSettings([]byte(strings.Replace(config, "demo.example.test", "example.test", 1)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := manifests(s, receipt{OS: map[string]string{"workbench": "fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	want := "MEMQL_IDENTITY_CORS_ALLOWED_ORIGINS=https://os.example.test"
	n := 0
	for _, line := range strings.Split(string(f["deploy/k8s/config.env"]), "\n") {
		if line == want {
			n++
		}
	}
	if n != 1 {
		t.Errorf("want exactly one line %q in deploy/k8s/config.env, found %d", want, n)
	}
}
