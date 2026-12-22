package main

import (
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The API shows the sales of the project's development store, and it never
// holds the shop's credentials. The container beside it does. That one gets
// none of the instance's own secrets, and leaves the API only totals.
func TestSalesReportKeepsTheShopsCredentialsFromTheAPI(t *testing.T) {
	first, second := strings.Repeat("a", 64), strings.Repeat("b", 64)
	project := strings.Replace(config, "{", `{"salesReport":{"developmentStore":"self/shop/example.myshopify.com","readers":["`+first+`","`+second+`"]},`, 1)
	_, out := rendered(t, project)
	for node, doc := range nodes(t, out) {
		if node != "api" {
			if strings.Contains(doc, "COMMERCE") || strings.Contains(doc, "commerce") || strings.Contains(doc, "sales") {
				t.Errorf("%s has a part of the sales report", node)
			}
			continue
		}
		pod := tree(t, doc).(map[string]any)["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
		api := named(pod["containers"], "node")[0].(map[string]any)
		if n := len(pod["containers"].([]any)); n != 2 || pod["automountServiceAccountToken"] != false {
			t.Errorf("the API's pod has %d containers, and automountServiceAccountToken is %v", n, pod["automountServiceAccountToken"])
		}
		for what, c := range map[string]struct {
			got  []any
			want string
		}{
			"all that the reader has": {named(pod["containers"], "commerce-reader"), `
- name: commerce-reader
  image: fixture-api
  imagePullPolicy: Always
  args: [commerce-reader]
  env:
  - {name: MEMQL_COMMERCE_REFERENCES, value: "on"}
  - {name: MEMQL_COMMERCE_DIR, value: /run/sales/data}
  - {name: MEMQL_COMMERCE_DEVELOPMENT_STORE, value: self/shop/example.myshopify.com}
  securityContext: {allowPrivilegeEscalation: false, readOnlyRootFilesystem: true, capabilities: {drop: [ALL]}}
  resources: {requests: {cpu: 10m, memory: 32Mi}, limits: {cpu: 250m, memory: 160Mi}}
  volumeMounts:
  - {name: sales-report, mountPath: /run/sales}
  - {name: sales-source, mountPath: /etc/commerce, readOnly: true}`},
			"what the API is told": {named(api["env"], "MEMQL_COMMERCE_"), `
- {name: MEMQL_COMMERCE_READERS_SHA256, value: "` + first + `,` + second + `"}
- {name: MEMQL_COMMERCE_DIR, value: /run/sales/data}
- {name: MEMQL_COMMERCE_DEVELOPMENT_STORE, value: self/shop/example.myshopify.com}`},
			"what the API can read": {named(api["volumeMounts"], "sales-"), `
- {name: sales-report, mountPath: /run/sales, readOnly: true}`},
			"where it lies": {named(pod["volumes"], "sales-"), `
- {name: sales-report, emptyDir: {medium: Memory, sizeLimit: 12Mi}}
- {name: sales-source, secret: {secretName: commerce-sandbox-reader, defaultMode: 288, items: [{key: credentials, path: credentials}]}}`},
		} {
			if want := tree(t, c.want); !reflect.DeepEqual(any(c.got), want) {
				t.Errorf("%s: got\n%v\nexpected\n%v", what, c.got, want)
			}
		}
	}

	if _, out := rendered(t, config); strings.Contains(string(out), "COMMERCE") || strings.Contains(string(out), "sales") {
		t.Error("a part of the sales report is there without the setting")
	}
}

func tree(t *testing.T, text string) (v any) {
	t.Helper()
	if err := yaml.Unmarshal([]byte(text), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// named picks the entries of a list whose names start with a prefix.
func named(list any, prefix string) (found []any) {
	entries, _ := list.([]any)
	for _, e := range entries {
		if name, _ := e.(map[string]any)["name"].(string); strings.HasPrefix(name, prefix) {
			found = append(found, e)
		}
	}
	return found
}
