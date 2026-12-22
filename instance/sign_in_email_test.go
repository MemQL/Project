package main

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// The links that sign people in go out through the one service the project
// names, and to the one page that may use them. Only the sign-in node learns
// of both, and without the setting it offers no email.
func TestOnlyTheSignInNodeSendsSignInEmails(t *testing.T) {
	const prefix = "MEMQL_IDENTITY_BROWSER_"
	line := regexp.MustCompile(`- name: ` + prefix + `(\w+)\n +value: (.+)\n`)
	for setting, identity := range map[string]map[string]string{
		"": {},
		`"signInEmail":{"from":"no-reply@example.test","endpoint":"https://client.communication.azure.com"},`: {
			"ORIGIN": "https://os.demo.example.test", "PROVIDER": "email",
			"FROM": "no-reply@example.test", "ACS_ENDPOINT": "https://client.communication.azure.com",
		},
	} {
		_, out := rendered(t, strings.Replace(config, "{", "{"+setting, 1))
		for node, doc := range nodes(t, out) {
			want := map[string]string{}
			if node == "identity" {
				want = identity
			}
			got := map[string]string{}
			for _, m := range line.FindAllStringSubmatch(doc, -1) {
				got[m[1]] = m[2]
			}
			if !reflect.DeepEqual(got, want) || strings.Count(doc, prefix) != len(want) {
				t.Errorf("setting %q: %s has %v, expected %v", setting, node, got, want)
			}
		}
	}
}
