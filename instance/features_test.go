package main

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// The optional parts of MemQL/OS stay off until the project names them. Then
// each is a switch on the nodes that need it, and on no other: with the one for
// reviews, for example, the sites node would let the sites show them.
func TestFeaturesSwitchOnTheirNodes(t *testing.T) {
	name := regexp.MustCompile(`(?m)^  name: (.+)$`)
	on := regexp.MustCompile(`- name: (\w+)\n +value: "on"\n`)
	sites := []string{"MEMQL_PUBLIC_REQUEST_HEALTH", "MEMQL_CONSENTED_AUDIENCE", "MEMQL_FLEET"}
	for setting, want := range map[string]map[string][]string{
		"":                      {},
		`"features":["fleet"],`: {"api": {"MEMQL_FLEET"}, "sites": {"MEMQL_FLEET"}},
		`"features":["fleetPreview","fleet","productReviews","generatedChanges","consentedAudience","publicRequestHealth"],`: {
			"api": append(sites[:3:3], "MEMQL_GENERATED_CHANGES", "MEMQL_PRODUCT_REVIEWS", "MEMQL_FLEET_PREVIEW"), "sites": sites,
		},
	} {
		_, out := rendered(t, strings.Replace(config, "{", "{"+setting, 1))
		nodes := 0
		for _, doc := range strings.Split(string(out), "\n---\n") {
			if !strings.Contains(doc, "kind: Deployment\n") {
				continue
			}
			nodes++
			node := name.FindStringSubmatch(doc)[1]
			var got []string
			for _, m := range on.FindAllStringSubmatch(doc, -1) {
				got = append(got, m[1])
			}
			if !reflect.DeepEqual(got, want[node]) {
				t.Errorf("setting %q: %s has %v on, expected %v", setting, node, got, want[node])
			}
		}
		if nodes != 4 {
			t.Errorf("setting %q: expected four nodes, found %d", setting, nodes)
		}
	}
}
