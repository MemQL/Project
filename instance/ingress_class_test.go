package main

import (
	"bytes"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// rendered makes a project's files and what the cluster gets from them.
func rendered(t *testing.T, project string) (files, []byte) {
	t.Helper()
	s, err := parseSettings([]byte(project))
	if err != nil {
		t.Fatal(err)
	}
	images := map[string]string{"api": "fixture-api", "identity": "fixture-identity", "sites": "fixture-sites", "workbench": "fixture-workbench"}
	f, err := manifests(s, receipt{OS: images})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := f.write(dir); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("kubectl", "kustomize", filepath.Join(dir, "deploy", "k8s")).Output()
	if err != nil {
		t.Fatalf("kubectl kustomize: %v", err)
	}
	return f, out
}

// nodes finds the Deployment of each node in what the cluster gets.
func nodes(t *testing.T, out []byte) map[string]string {
	t.Helper()
	found := map[string]string{}
	for _, doc := range strings.Split(string(out), "\n---\n") {
		if strings.Contains(doc, "kind: Deployment\n") {
			found[regexp.MustCompile(`(?m)^  name: (.+)$`).FindStringSubmatch(doc)[1]] = doc
		}
	}
	if len(found) != 4 {
		t.Fatalf("expected four nodes, found %d", len(found))
	}
	return found
}

// An ingress controller ignores an Ingress that names no class, unless its own
// class is the cluster's default. Argo CD then waits on the unready routes and
// never starts the nodes. So a project can name the class, and then every
// route names it, and so do the custom domains the workbench routes.
func TestRoutesNameTheProjectsIngressClass(t *testing.T) {
	// 1 is a class's name too, and has to stay text.
	for _, class := range []string{"internal", "1", ""} {
		var want any
		project := config
		if class != "" {
			want = class
			project = strings.Replace(config, "{", `{"ingressClass":"`+class+`",`, 1)
		}
		f, out := rendered(t, project)
		routes := 0
		for docs := yaml.NewDecoder(bytes.NewReader(out)); ; {
			var obj struct {
				Kind     string
				Metadata struct{ Name string }
				Spec     map[string]any
			}
			if err := docs.Decode(&obj); err == io.EOF {
				break
			} else if err != nil {
				t.Fatal(err)
			}
			if obj.Kind != "Ingress" {
				continue
			}
			routes++
			if got := obj.Spec["ingressClassName"]; got != want {
				t.Errorf("class %q: the Ingress %s names %#v", class, obj.Metadata.Name, got)
			}
		}
		if routes != 2 {
			t.Errorf("expected the instance and grpc Ingresses, found %d", routes)
		}
		// Empty means nginx to the workbench.
		if line := "\nMEMQL_CUSTOM_DOMAIN_INGRESS_CLASS=" + class + "\n"; strings.Count(string(f["deploy/k8s/config.env"]), line) != 1 {
			t.Errorf("deploy/k8s/config.env does not hold %q once", strings.TrimSpace(line))
		}
	}
}
