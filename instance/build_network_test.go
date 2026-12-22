package main

import (
	"strings"
	"testing"
)

// A site that installs packages needs a network that reaches their registry.
// The project names it, and the workbench runs every build on it.
func TestTheWorkbenchBuildsOnTheProjectsNetwork(t *testing.T) {
	for setting, network := range map[string]string{"": "none", `"buildNetwork":"npm-only",`: "npm-only"} {
		s, err := parseSettings([]byte(strings.Replace(config, "{", "{"+setting, 1)))
		if err != nil {
			t.Fatal(err)
		}
		f, err := manifests(s, receipt{OS: map[string]string{"workbench": "fixture"}})
		if err != nil {
			t.Fatal(err)
		}
		if want := `{name: MEMQL_DEPLOYABLES_BUILD_NETWORK, value: "` + network + `"}`; strings.Count(string(f["deploy/k8s/kustomization.yaml"]), want) != 1 {
			t.Errorf("setting %q: want %s once", setting, want)
		}
	}
}
