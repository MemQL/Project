// Command instance stamps one project and keeps its checked-in Kustomize
// trees in sync with its settings and image receipt. It never applies them.
package main

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"
)

//go:embed templates
var templates embed.FS

type files map[string][]byte

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "use the project Makefile")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(mode string) error {
	configPath, pinPath := "project.json", "image-pins.json"
	if mode == "init" {
		configPath, pinPath = os.Getenv("PROJECT_CONFIG"), os.Getenv("IMAGE_PINS")
		if configPath == "" || pinPath == "" || os.Getenv("PROJECT_DIR") == "" {
			return errors.New("set PROJECT_CONFIG, IMAGE_PINS and a new PROJECT_DIR")
		}
	}
	config, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	settings, err := parseSettings(config)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(pinPath)
	if err != nil {
		return err
	}
	pins, err := parsePins(raw)
	if err != nil {
		return err
	}

	output, err := manifests(settings, pins)
	if err != nil {
		return err
	}
	switch mode {
	case "init":
		return start(os.Getenv("PROJECT_DIR"), settings, config, raw, output)
	case "generate":
		return output.write(".")
	case "render", "render-argocd", "check":
		if err := output.verify(); err != nil {
			return err
		}
		if mode == "render" {
			return render("deploy/k8s", os.Stdout)
		}
		if mode == "render-argocd" {
			return render("deploy/argocd", os.Stdout)
		}
		if err := render("deploy/k8s", io.Discard); err != nil {
			return err
		}
		return render("deploy/argocd", io.Discard)
	default:
		return errors.New("unknown project command")
	}
}

func render(dir string, stdout io.Writer) error {
	cmd := exec.Command("kubectl", "kustomize", dir)
	cmd.Stdout = stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func start(dir string, s settings, config, raw []byte, out files) error {
	// The destination must not exist. Copy only the reusable generator and
	// its tests, never the starter's checkout or the caller's environment.
	module := strings.TrimSuffix(strings.TrimPrefix(s.Repository, "https://"), ".git")
	out["go.mod"] = []byte("module " + module + "\n\ngo 1.26.8\n\ntoolchain go1.27.5\n")
	out["memql-package.yaml"] = []byte("formatVersion: 1\nname: " + s.Namespace + "\n")
	out["project.json"] = config
	out["image-pins.json"] = raw
	for _, name := range []string{"instance/main.go", "instance/inputs.go", "instance/inputs_test.go"} {
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		out[name] = data
	}
	for _, name := range []string{"access.yaml", "argocd.yaml", "config.env", "ingress.yaml", "kustomization.yaml", "pipeline-isolation.yaml", "pipeline-worker.yaml", "pipelines.md", "role.yaml", "project.Makefile"} {
		data, err := templates.ReadFile("templates/" + name)
		if err != nil {
			return err
		}
		out["instance/templates/"+name] = data
	}
	out["Makefile"] = out["instance/templates/project.Makefile"]
	dir = filepath.Clean(dir)
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		return errors.New("PROJECT_DIR must be a new directory")
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".project-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := out.write(tmp); err != nil {
		return err
	}
	return os.Rename(tmp, dir)
}

// Refuse links even to another file inside the same project. A generated
// path must not redirect into a package or a sibling instance.
func (f files) open(dir string) (*os.Root, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	for name := range f {
		for path := name; path != "."; path = filepath.Dir(path) {
			st, err := root.Lstat(path)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil || (path == name && !st.Mode().IsRegular()) || (path != name && !st.IsDir()) {
				root.Close()
				return nil, fmt.Errorf("unsafe generated path %s", path)
			}
		}
	}
	return root, nil
}

func (f files) write(dir string) error {
	root, err := f.open(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	// Stage each replacement so a hard link cannot overwrite its original.
	stage := ".generate-" + rand.Text()
	if err := root.Mkdir(stage, 0700); err != nil {
		return err
	}
	defer root.RemoveAll(stage)
	tmp := filepath.Join(stage, "next")
	for name, data := range f {
		if err := root.MkdirAll(filepath.Dir(name), 0755); err != nil {
			return err
		}
		if err := root.WriteFile(tmp, data, 0644); err != nil {
			return err
		}
		if err := root.Rename(tmp, name); err != nil {
			return err
		}
	}
	return nil
}

func (f files) verify() error {
	root, err := f.open(".")
	if err != nil {
		return err
	}
	defer root.Close()
	for name, want := range f {
		got, err := root.ReadFile(name)
		if err != nil || !bytes.Equal(got, want) {
			return fmt.Errorf("%s has drifted, review changes and use make generate", name)
		}
	}
	return nil
}

// Resolve the released shared profile without a local checkout, workspace
// replacement or private dependency. No server or cluster state is read.
func (f files) sharedProfile() error {
	const version = "github.com/MemQL/Engine@v1.0.0-alpha.5"
	const checksum = "h1:7DAxABKXf5vK34eFPi3RBTQ5NDY+FXGFR0iuy2xFWVM="
	raw, err := exec.Command("go", "mod", "download", "-json", version).Output()
	if err != nil {
		return fmt.Errorf("download %s: %w", version, err)
	}
	var module struct{ Dir, Sum string }
	if json.Unmarshal(raw, &module) != nil || module.Sum != checksum || module.Dir == "" {
		return errors.New("unverified Engine module")
	}
	profile := os.DirFS(filepath.Join(module.Dir, "deploy", "instance"))
	for _, name := range []string{"base/kustomization.yaml", "base/files.yaml", "base/identity.yaml", "base/api.yaml", "shared/kustomization.yaml"} {
		data, err := fs.ReadFile(profile, name)
		if err != nil {
			return err
		}
		f["deploy/k8s/"+name] = data
	}
	return nil
}

func manifests(s settings, p receipt) (files, error) {
	out := files{}
	if err := out.sharedProfile(); err != nil {
		return nil, err
	}
	out["deploy/argocd/kustomization.yaml"] = []byte("apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: [application.yaml]\n")
	paths := map[string]string{
		"k8s/kustomization.yaml":           "kustomization.yaml",
		"k8s/config.env":                   "config.env",
		"k8s/sites/kustomization.yaml":     "role.yaml",
		"k8s/workbench/kustomization.yaml": "role.yaml",
		"k8s/workbench/access.yaml":        "access.yaml",
		"k8s/ingress.yaml":                 "ingress.yaml",
		"argocd/application.yaml":          "argocd.yaml",
	}
	if s.HostedPipeline != nil {
		paths["pipelines/README.md"] = "pipelines.md"
		paths["pipelines/isolation.yaml"] = "pipeline-isolation.yaml"
		paths["pipelines/worker.yaml"] = "pipeline-worker.yaml"
	}
	for path, name := range paths {
		tmpl, err := template.New(name).Option("missingkey=error").ParseFS(templates, "templates/"+name)
		if err != nil {
			return nil, err
		}
		data := struct {
			settings
			Images map[string]string
			Role   string
		}{s, p.OS, filepath.Base(filepath.Dir(path))}
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, data); err != nil {
			return nil, err
		}
		out["deploy/"+path] = buf.Bytes()
	}
	return out, nil
}
