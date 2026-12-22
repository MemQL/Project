package starter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// starterDir is the starter's own checkout, two folders up from this test.
const starterDir = "../.."

func makeIn(t *testing.T, dir string, wantSuccess bool, args ...string) string {
	t.Helper()
	cmd := exec.Command("make", append([]string{"-s", "--no-print-directory"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "MAKEFLAGS=", "MAKEOVERRIDES=")
	out, err := cmd.CombinedOutput()
	if (err == nil) != wantSuccess {
		t.Fatalf("make %s: %v\n%s", args[0], err, out)
	}
	return string(out)
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func write(t *testing.T, dir, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func receipt(t *testing.T) map[string]map[string]string {
	t.Helper()
	pins := map[string]map[string]string{}
	i := 0
	for group, roles := range map[string][]string{"os": {"api", "identity", "sites", "workbench"}, "engine": {"api", "identity", "database"}} {
		pins[group] = map[string]string{}
		for _, role := range roles {
			i++
			pins[group][role] = fmt.Sprintf("registry.example.test/unit/%s-%s@sha256:%064x", group, role, i)
		}
	}
	return pins
}

func projectInput(t *testing.T) (string, []string, map[string]map[string]string) {
	root := t.TempDir()
	out := filepath.Join(root, "new project")
	pins := receipt(t)
	raw, err := json.Marshal(pins)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "pins.json", string(raw))
	write(t, root, "config.json", `{"namespace":"demo","domain":"demo.example.test","repository":"https://git.example.test/unit/demo.git","revision":"main","customDomainIssuer":"acme-example"}`)
	return out, []string{"init", "PROJECT_DIR=" + out, "PROJECT_CONFIG=" + filepath.Join(root, "config.json"), "IMAGE_PINS=" + filepath.Join(root, "pins.json")}, pins
}

func TestStartAndRenderSharedInstance(t *testing.T) {
	out, args, pins := projectInput(t)
	makeIn(t, starterDir, true, args...)
	makeIn(t, out, true, "test")
	makeIn(t, out, true, "build")
	if !strings.Contains(read(t, out, "go.mod"), "go 1.26.8\n\ntoolchain go1.27.5\n") {
		t.Error("wrong generated toolchain")
	}
	if !strings.HasPrefix(read(t, out, "go.mod"), "module git.example.test/unit/demo\n") {
		t.Error("module was not renamed")
	}
	if got := read(t, out, "memql-package.yaml"); got != "formatVersion: 1\nname: demo\n" {
		t.Errorf("package = %q", got)
	}
	for _, name := range []string{".git", "clients", "AGENTS.md", "tests"} {
		if _, err := os.Lstat(filepath.Join(out, name)); !os.IsNotExist(err) {
			t.Errorf("unexpected %s", name)
		}
	}
	// Also those of the parts that this project has not turned on.
	templates, err := os.ReadDir(filepath.Join(starterDir, "instance/templates"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range templates {
		if name := "instance/templates/" + file.Name(); read(t, out, name) != read(t, starterDir, name) {
			t.Errorf("the project has another %s", name)
		}
	}
	rendered := makeIn(t, out, true, "render")
	if rendered != makeIn(t, out, true, "render") {
		t.Fatal("render is unstable")
	}
	checkInstance(t, rendered, pins["os"])
	checkArgo(t, makeIn(t, out, true, "render-argocd"))

	write(t, out, "owner-file", "keep")
	makeIn(t, starterDir, false, args...)
	if read(t, out, "owner-file") != "keep" {
		t.Fatal("reinitialized existing project")
	}
	old := read(t, out, "image-pins.json")
	next := fmt.Sprintf("registry.example.test/unit/os-api@sha256:%064x", 42)
	write(t, out, "image-pins.json", strings.ReplaceAll(old, pins["os"]["api"], next))
	makeIn(t, out, false, "test")
	makeIn(t, out, false, "render")
	makeIn(t, out, true, "generate")
	pins["os"]["api"] = next
	checkInstance(t, makeIn(t, out, true, "render"), pins["os"])
	if read(t, out, "owner-file") != "keep" {
		t.Fatal("regeneration removed package files")
	}

	target := "deploy/k8s/kustomization.yaml"
	write(t, out, target, read(t, out, target)+"\nresources: [https://example.test/untrusted]\n")
	makeIn(t, out, false, "render")
	makeIn(t, out, false, "test")
}

func TestGenerateDoesNotFollowPackageLinks(t *testing.T) {
	out, args, _ := projectInput(t)
	makeIn(t, starterDir, true, args...)
	target := filepath.Join(out, "deploy/k8s/config.env")
	write(t, out, "owner-file", "keep")
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../owner-file", target); err != nil {
		t.Fatal(err)
	}
	makeIn(t, out, false, "generate")
	if read(t, out, "owner-file") != "keep" {
		t.Fatal("overwrote another file through a symlink")
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(out, "owner-file"), target); err != nil {
		t.Fatal(err)
	}
	makeIn(t, out, true, "generate")
	if read(t, out, "owner-file") != "keep" {
		t.Fatal("overwrote another file through a hard link")
	}
	if err := os.Rename(filepath.Join(out, "deploy"), filepath.Join(out, "real")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(out, "deploy")); err != nil {
		t.Fatal(err)
	}
	makeIn(t, out, false, "generate")
	makeIn(t, out, false, "render")
}

func TestInvalidInputDoesNotCreateProjectOrPrintInput(t *testing.T) {
	out, args, _ := projectInput(t)
	write(t, filepath.Dir(out), "config.json", `{"domain":"example.test","password":"do-not-print"}`)
	result := makeIn(t, starterDir, false, args...)
	if strings.Contains(result, "do-not-print") {
		t.Error("printed input")
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Fatal("created project despite invalid input")
	}
}

type object map[string]any

func resources(t *testing.T, raw string) []object {
	t.Helper()
	var all []object
	dec := yaml.NewDecoder(bytes.NewBufferString(raw))
	for {
		var obj object
		err := dec.Decode(&obj)
		if err == io.EOF {
			return all
		}
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, obj)
	}
}

func at(t *testing.T, obj any, keys ...string) any {
	t.Helper()
	for _, key := range keys {
		switch value := obj.(type) {
		case object:
			obj = value[key]
		case map[string]any:
			obj = value[key]
		case []any:
			if key != "0" || len(value) != 1 {
				t.Fatalf("expected one %s, got %v", keys, value)
			}
			obj = value[0]
		default:
			t.Fatalf("no %s in %v", keys, obj)
		}
	}
	return obj
}

func checkInstance(t *testing.T, raw string, pins map[string]string) {
	t.Helper()
	for _, bad := range []string{"engine-database", "kind: Secret\n", "postgres://", "hostPath:", "docker.sock", "docker-local", "ALLOW_INSECURE_BOOTSTRAP", "memql-local-node", "pipelines", "privileged: true"} {
		if strings.Contains(raw, bad) {
			t.Fatalf("unexpected %s", bad)
		}
	}
	dep := map[string]bool{}
	svc := map[string]bool{}
	config := ""
	mappings := map[string]string{}
	access := map[string]bool{}
	for _, obj := range resources(t, raw) {
		if at(t, obj, "metadata", "namespace") != "demo" {
			t.Fatalf("wrong namespace in %s", obj["kind"])
		}
		name := at(t, obj, "metadata", "name").(string)
		switch obj["kind"] {
		case "Deployment":
			if dep[name] || pins[name] == "" {
				t.Fatalf("unexpected deployment %s", name)
			}
			dep[name] = true
			if at(t, obj, "spec", "replicas") != 1 || at(t, obj, "spec", "template", "metadata", "labels", "app.kubernetes.io/name") != name || at(t, obj, "spec", "selector", "matchLabels", "app.kubernetes.io/name") != name {
				t.Errorf("wrong selectors or replicas for %s", name)
			}
			pod := at(t, obj, "spec", "template", "spec")
			c := at(t, pod, "containers", "0")
			if at(t, c, "image") != pins[name] || at(t, c, "imagePullPolicy") != "Always" {
				t.Errorf("wrong image for %s", name)
			}
			if at(t, pod, "securityContext", "runAsNonRoot") != true || at(t, c, "securityContext", "allowPrivilegeEscalation") != false {
				t.Errorf("lost security context %s", name)
			}
			// Only the workbench reaches the Kubernetes API, under its own
			// account, to manage the routes and certificates of custom domains.
			if name == "workbench" {
				if at(t, pod, "automountServiceAccountToken") != true || at(t, pod, "serviceAccountName") != "workbench" {
					t.Errorf("workbench must run as its own service account")
				}
			} else if at(t, pod, "automountServiceAccountToken") != false || pod.(object)["serviceAccountName"] != nil {
				t.Errorf("%s must not reach the Kubernetes API", name)
			}
			env := map[string]any{}
			for _, entry := range at(t, c, "env").([]any) {
				key := at(t, entry, "name").(string)
				if env[key] != nil {
					t.Fatal("duplicate " + key)
				}
				env[key] = entry
			}
			for _, k := range []string{"MEMQL_DATABASE_DSN", "MEMQL_MASTER_KEY", "MEMQL_NODE_BOOTSTRAP_TOKEN"} {
				if at(t, env[k], "valueFrom", "secretKeyRef", "name") != "instance-secrets" || at(t, env[k], "valueFrom", "secretKeyRef", "key") != k {
					t.Errorf("missing external %s", k)
				}
			}
			nodeType := name
			if name == "api" {
				nodeType = "bff"
			}
			if at(t, env["MEMQL_NODE_TYPE"], "value") != nodeType {
				t.Errorf("wrong node type %s", name)
			}
			if (env["MEMQL_IDENTITY_SIGNING_KEY_B64"] != nil) != (name == "identity") {
				t.Fatal("identity signing key not isolated")
			}
			if (env["DOCKER_HOST"] != nil) != (name == "workbench") {
				t.Fatal("builder access not isolated")
			}
			if name == "workbench" {
				for k, want := range map[string]string{"DOCKER_HOST": "tcp://builder:2376", "DOCKER_TLS_VERIFY": "1", "MEMQL_DEPLOYABLES_BUILD_NETWORK": "none", "MEMQL_DEPLOYABLES_BUILD_IMAGE": pins["workbench"]} {
					if at(t, env[k], "value") != want {
						t.Errorf("workbench %s", k)
					}
				}
				if at(t, c, "readinessProbe", "httpGet", "scheme") != "HTTPS" || env["MEMQL_HTTP_TLS_CERT_FILE"] == nil || env["MEMQL_HTTP_TLS_KEY_FILE"] == nil {
					t.Fatal("workbench requires TLS")
				}
			}
			if name == "api" && at(t, env["MEMQL_DEPLOYABLES_BUILD_URL"], "value") != "https://workbench:8080" {
				t.Fatal("build dispatch requires HTTPS")
			}
			storage := false
			for _, volume := range at(t, pod, "volumes").([]any) {
				if at(t, volume, "name") == "files" && at(t, volume, "persistentVolumeClaim", "claimName") == "instance-files" {
					storage = true
				}
				if at(t, volume, "name") == "builder" {
					if name != "workbench" {
						t.Fatal("builder credentials exposed")
					}
					// The names cert-manager gives a certificate, as the files Docker reads.
					want := []any{object{"key": "ca.crt", "path": "ca.pem"}, object{"key": "tls.crt", "path": "cert.pem"}, object{"key": "tls.key", "path": "key.pem"}}
					if got := at(t, volume, "secret", "items"); !reflect.DeepEqual(got, want) {
						t.Errorf("the builder's certificate is mounted as %v", got)
					}
				}
			}
			if !storage {
				t.Fatalf("%s missing file volume", name)
			}
		case "Service":
			if svc[name] || pins[name] == "" || at(t, obj, "spec", "selector", "app.kubernetes.io/name") != name {
				t.Fatalf("unexpected service %s", name)
			}
			svc[name] = true
		case "ConfigMap":
			if config != "" {
				t.Fatal("multiple configuration resources")
			}
			config = name
			if at(t, obj, "data", "MEMQL_IDENTITY_BASE_URL") != "https://identity.demo.example.test" || at(t, obj, "data", "MEMQL_DOMAIN") != "demo.example.test" {
				t.Fatal("bad identity configuration")
			}
			if at(t, obj, "data", "MEMQL_CUSTOM_DOMAIN_ACME_ISSUER") != "acme-example" {
				t.Fatal("custom domains do not name the project's certificate issuer")
			}
		case "Ingress":
			hosts := map[string]bool{}
			for _, entry := range at(t, obj, "spec", "tls").([]any) {
				if at(t, entry, "secretName") == nil {
					t.Fatal("no TLS")
				}
				for _, h := range at(t, entry, "hosts").([]any) {
					hosts[h.(string)] = true
				}
			}
			for _, rule := range at(t, obj, "spec", "rules").([]any) {
				host := at(t, rule, "host").(string)
				if !hosts[host] || mappings[host] != "" {
					t.Fatal("wrong TLS or duplicate route " + host)
				}
				service := at(t, rule, "http", "paths", "0", "backend", "service")
				mappings[host] = fmt.Sprint(at(t, service, "name"), "/", at(t, service, "port", "name"))
			}
		case "NetworkPolicy":
		case "ServiceAccount":
			if name != "workbench" || access["account"] {
				t.Fatalf("unexpected service account %s", name)
			}
			access["account"] = true
		case "Role":
			want := []any{
				object{"apiGroups": []any{"networking.k8s.io"}, "resources": []any{"ingresses"}, "verbs": []any{"get", "list", "create", "update", "patch", "delete"}},
				object{"apiGroups": []any{"cert-manager.io"}, "resources": []any{"certificates"}, "verbs": []any{"get", "list", "create", "update", "patch", "delete"}},
			}
			if name != "custom-domains" || access["role"] || !reflect.DeepEqual(at(t, obj, "rules"), want) {
				t.Fatalf("unexpected role %s: %v", name, obj["rules"])
			}
			access["role"] = true
		case "RoleBinding":
			subjects := []any{object{"kind": "ServiceAccount", "name": "workbench", "namespace": "demo"}}
			if name != "custom-domains" || access["binding"] || at(t, obj, "roleRef", "kind") != "Role" || at(t, obj, "roleRef", "name") != "custom-domains" || !reflect.DeepEqual(at(t, obj, "subjects"), subjects) {
				t.Fatalf("unexpected role binding %s", name)
			}
			access["binding"] = true
		default:
			t.Fatalf("unexpected resource %v", obj["kind"])
		}
	}
	if !access["account"] || !access["role"] || !access["binding"] {
		t.Fatalf("the workbench's access to custom domains is incomplete: %v", access)
	}
	if len(dep) != 4 || len(svc) != 4 || config == "" || strings.Count(raw, "name: "+config) != 5 {
		t.Fatal("expected four nodes with services and a shared config")
	}
	want := map[string]string{"api.demo.example.test": "api/http", "grpc.demo.example.test": "api/grpc", "identity.demo.example.test": "identity/http", "demo.example.test": "sites/http", "*.demo.example.test": "sites/http"}
	if fmt.Sprint(want) != fmt.Sprint(mappings) {
		t.Errorf("routes = %v", mappings)
	}
}

func checkArgo(t *testing.T, raw string) {
	all := resources(t, raw)
	if len(all) != 2 || strings.Contains(raw, "*") {
		t.Fatal("need one scoped project and one application")
	}
	names := map[string]bool{}
	for _, obj := range all {
		if at(t, obj, "metadata", "namespace") != "argocd" || at(t, obj, "metadata", "name") != "demo" {
			t.Fatal("invalid Argo metadata")
		}
		spec := at(t, obj, "spec")
		kind := obj["kind"].(string)
		names[kind] = true
		const repo = "https://git.example.test/unit/demo.git"
		switch kind {
		case "Application":
			if at(t, spec, "source", "repoURL") != repo || at(t, spec, "source", "path") != "deploy/k8s" || at(t, spec, "source", "targetRevision") != "main" || at(t, spec, "destination", "namespace") != "demo" || at(t, spec, "project") != "demo" || at(t, spec, "syncPolicy") != nil {
				t.Error("application mis-scoped")
			}
		case "AppProject":
			if at(t, spec, "sourceRepos", "0") != repo || at(t, spec, "destinations", "0", "namespace") != "demo" || at(t, spec, "clusterResourceWhitelist") != nil || at(t, spec, "namespaceResourceWhitelist") == nil {
				t.Fatal("project mis-scoped")
			}
			kinds := []string{}
			for _, entry := range at(t, spec, "namespaceResourceWhitelist").([]any) {
				kinds = append(kinds, fmt.Sprint(at(t, entry, "group"), "/", at(t, entry, "kind")))
			}
			want := []string{"/ConfigMap", "/Service", "apps/Deployment", "networking.k8s.io/Ingress", "networking.k8s.io/NetworkPolicy",
				"/ServiceAccount", "rbac.authorization.k8s.io/Role", "rbac.authorization.k8s.io/RoleBinding"}
			if !reflect.DeepEqual(kinds, want) {
				t.Fatalf("project admits %v, want %v", kinds, want)
			}
		}
	}
	if !names["Application"] || !names["AppProject"] {
		t.Fatal("wrong Argo resources")
	}
}
