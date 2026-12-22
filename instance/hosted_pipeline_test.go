package main

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// An operator applies the dispatcher and the sealed namespace of its Jobs.
// They stay out of deploy/k8s, which Argo CD syncs. All a run can reach is
// what these files name.
func TestHostedPipelineIsolation(t *testing.T) {
	step := "registry.example.test/unit/steps@sha256:" + strings.Repeat("a", 64)
	project := strings.Replace(config, "{", `{"features":["generatedChanges"],"hostedPipeline":{"package":"shop","image":"`+step+`"},`, 1)
	f, out := rendered(t, project)
	infra, worker := string(f["deploy/pipelines/isolation.yaml"]), string(f["deploy/pipelines/worker.yaml"])
	for _, required := range []string{
		"kind: Namespace\nmetadata:\n  name: demo-jobs\n  labels:\n    pod-security.kubernetes.io/enforce: restricted\n",
		"kind: NetworkPolicy\nmetadata: {namespace: demo-jobs, name: sealed}\nspec:\n  podSelector: {}\n  policyTypes: [Ingress, Egress]\n---",
		"kind: ServiceAccount\nmetadata: {namespace: \"demo\", name: pipeline-worker}\nautomountServiceAccountToken: false\n",
		"kind: Role\nmetadata: {namespace: demo-jobs, name: pipeline-worker}\n",
		"resources: [networkpolicies]\n    verbs: [list]\n", "resources: [jobs]\n    verbs: [create, get, list, delete]\n",
		"resources: [secrets]\n    verbs: [create, list]\n", "resources: [pods]\n    verbs: [list]\n",
		"kind: RoleBinding\nmetadata: {namespace: demo-jobs, name: pipeline-worker}\n", "{kind: ServiceAccount, namespace: \"demo\", name: pipeline-worker}",
	} {
		if strings.Count(infra, required) != 1 {
			t.Errorf("isolation.yaml: want %q once", required)
		}
	}
	for _, required := range []string{
		"metadata: {name: pipeline-worker, namespace: \"demo\"}", "replicas: 1", "type: Recreate", "serviceAccountName: pipeline-worker",
		"runAsNonRoot: true", "allowPrivilegeEscalation: false", "readOnlyRootFilesystem: true", "drop: [ALL]",
		`image: "fixture-api"`, "args: [pipeline-worker]", "pipeline-ready", "{secretName: pipeline-queue, defaultMode: 0440}",
		`{name: MEMQL_HOSTED_PIPELINE_IMAGE, value: "` + step + `"}`, "{name: MEMQL_PIPELINE_POOL, value: builds}", "{name: MEMQL_PIPELINE_NAMESPACE, value: demo-jobs}",
		"subPath: packages/snapshots/v1:deployables:package:shop, readOnly: true}", "subPath: pipeline-worker}",
	} {
		if strings.Count(worker, required) != 1 {
			t.Errorf("worker.yaml: want %q once", required)
		}
	}
	for _, bad := range []string{"ClusterRole", "kind: Secret\n", "envFrom:", "MEMQL_DATABASE_DSN", "instance-secrets", "hostPath", "privileged:", "pods/exec", "ingress:", "egress:", "MEMQL_HOSTED_PIPELINE_DELIVERY", "MEMQL_HOSTED_PIPELINE_ROUTES_FILE"} {
		if strings.Contains(infra+worker, bad) {
			t.Errorf("the dispatcher and its Jobs must not have %s", bad)
		}
	}
	// The API and the workbench check for the same image, and only the API
	// serves the inbox. No node can send the results anywhere.
	image := "MEMQL_HOSTED_PIPELINE_IMAGE=" + step
	want := map[string][]string{"api": {image, `MEMQL_HOSTED_PIPELINE_NOTIFICATIONS="on"`}, "workbench": {image}}
	for node, doc := range nodes(t, out) {
		var got []string
		for _, m := range regexp.MustCompile(`- name: (MEMQL_HOSTED_PIPELINE_\w+)\n +value: (.+)\n`).FindAllStringSubmatch(doc, -1) {
			got = append(got, m[1]+"="+m[2])
		}
		if !reflect.DeepEqual(got, want[node]) {
			t.Errorf("%s has %v, expected %v", node, got, want[node])
		}
	}
	if strings.Contains(string(out), "pipeline-worker") {
		t.Error("Argo CD must not get the dispatcher")
	}
	if page := string(f["deploy/pipelines/README.md"]); !strings.Contains(page, "`shop`") || !strings.Contains(page, "`demo-jobs`") {
		t.Error("the page does not name the package and the namespace of the Jobs")
	}

	f, out = rendered(t, config)
	for name := range f {
		if strings.HasPrefix(name, "deploy/pipelines") {
			t.Errorf("unexpected %s without the setting", name)
		}
	}
	if strings.Contains(string(out), "PIPELINE") {
		t.Error("unexpected pipeline settings without the setting")
	}
}
