package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type settings struct {
	Namespace  string `json:"namespace"`
	Domain     string `json:"domain"`
	Repository string `json:"repository"`
	Revision   string `json:"revision"`
	Operator   string `json:"operatorClient,omitempty"`
	// CustomDomainIssuer names the cert-manager ClusterIssuer that issues
	// the certificates of custom domains. Without one, custom domains stop
	// before issuing and say so.
	CustomDomainIssuer string `json:"customDomainIssuer,omitempty"`
	// IngressClass names the class of the cluster's ingress-nginx controller
	// that serves the instance's routes and custom domains. Without one, the
	// routes name none, which only works where that class is the cluster's
	// default, and custom domains use nginx.
	IngressClass string `json:"ingressClass,omitempty"`
	// BuildNetwork names the Docker network that site builds run on, such as
	// one that reaches only a package registry. The isolated daemon has to
	// have it. Without one, builds have no network.
	BuildNetwork string `json:"buildNetwork,omitempty"`
}

var (
	label    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	part     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	pathPart = regexp.MustCompile(`^[a-z0-9]+([._-][a-z0-9]+)*$`)
	sha      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// resourceName is a Kubernetes object name: DNS labels joined by dots.
	resourceName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)
)

func hostname(s string) bool {
	if len(s) > 253 || s == "" {
		return false
	}
	for _, l := range strings.Split(s, ".") {
		if !label.MatchString(l) {
			return false
		}
	}
	return true
}

func cleanName(s string) bool {
	return part.MatchString(s) && !strings.Contains(s, "..") && !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, ".lock")
}

// The standard JSON struct decoder folds case and accepts repeated keys.
// Both are ambiguous in a receipt. Consume exactly the named fields once.
func fields(raw []byte, allowed map[string]any) bool {
	if !json.Valid(raw) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, _ := d.Token(); t != json.Delim('{') {
		return false
	}
	for d.More() {
		t, err := d.Token()
		key, ok := t.(string)
		if err != nil || !ok || allowed[key] == nil {
			return false
		}
		var value json.RawMessage
		if d.Decode(&value) != nil || string(value) == "null" || json.Unmarshal(value, allowed[key]) != nil {
			return false
		}
		delete(allowed, key)
	}
	return true
}

func parseSettings(raw []byte) (settings, error) {
	var s settings
	var issuer, class, network *string
	if !fields(raw, map[string]any{
		"namespace": &s.Namespace, "domain": &s.Domain,
		"repository": &s.Repository, "revision": &s.Revision, "operatorClient": &s.Operator,
		"customDomainIssuer": &issuer, "ingressClass": &class, "buildNetwork": &network,
	}) {
		return settings{}, errors.New("invalid project settings JSON")
	}
	if issuer != nil {
		if len(*issuer) > 253 || !resourceName.MatchString(*issuer) {
			return settings{}, errors.New("expected the name of a certificate issuer")
		}
		s.CustomDomainIssuer = *issuer
	}
	if class != nil {
		if len(*class) > 253 || !resourceName.MatchString(*class) {
			return settings{}, errors.New("expected the name of an ingress class")
		}
		s.IngressClass = *class
	}
	s.BuildNetwork = "none"
	if network != nil {
		// The workbench refuses Docker's shared networks too, at every build.
		if !part.MatchString(*network) || *network == "host" || *network == "bridge" || *network == "default" {
			return settings{}, errors.New("expected the name of an isolated build network")
		}
		s.BuildNetwork = *network
	}
	if !label.MatchString(s.Namespace) || s.Namespace == "argocd" || s.Namespace == "default" || strings.HasPrefix(s.Namespace, "kube-") {
		return settings{}, errors.New("expected a dedicated namespace")
	}
	if !hostname("identity."+s.Domain) || !strings.Contains(s.Domain, ".") || net.ParseIP(s.Domain) != nil {
		return settings{}, errors.New("expected an instance DNS domain")
	}
	repo, err := url.Parse(s.Repository)
	if err != nil || repo.Scheme != "https" || repo.User != nil || !hostname(repo.Host) || !strings.Contains(repo.Host, ".") || s.Repository != "https://"+repo.Host+repo.Path {
		return settings{}, errors.New("expected an HTTPS Git repository URL with no credentials")
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(repo.Path, "/"), ".git"), "/")
	if len(parts) < 2 {
		return settings{}, errors.New("expected repository owner and name")
	}
	for _, p := range parts {
		if !cleanName(p) {
			return settings{}, errors.New("invalid repository path")
		}
	}
	for _, p := range strings.Split(s.Revision, "/") {
		if !cleanName(p) {
			return settings{}, errors.New("invalid Git revision")
		}
	}
	if s.Operator == "" {
		s.Operator = "memql-operator"
	}
	if !cleanName(s.Operator) || len(s.Operator) > 128 {
		return settings{}, errors.New("invalid operator client ID")
	}
	return s, nil
}

type receipt struct {
	Engine, OS map[string]string
}

func parsePins(raw []byte) (receipt, error) {
	var engine, os json.RawMessage
	if !fields(raw, map[string]any{"engine": &engine, "os": &os}) {
		return receipt{}, errors.New("invalid image receipt JSON")
	}
	p := receipt{Engine: map[string]string{}, OS: map[string]string{}}
	for _, set := range []struct {
		group string
		raw   json.RawMessage
		pins  map[string]string
		roles []string
	}{
		{"engine", engine, p.Engine, []string{"api", "database", "identity"}},
		{"os", os, p.OS, []string{"api", "identity", "sites", "workbench"}},
	} {
		values := make([]string, len(set.roles))
		targets := map[string]any{}
		for i, role := range set.roles {
			targets[role] = &values[i]
		}
		if !fields(set.raw, targets) {
			return receipt{}, fmt.Errorf("invalid %s image receipt", set.group)
		}
		for i, role := range set.roles {
			if !validPin(values[i], set.group+"-"+role) {
				return receipt{}, fmt.Errorf("invalid digest reference for %s-%s", set.group, role)
			}
			set.pins[role] = values[i]
		}
	}
	return p, nil
}

func validPin(ref, role string) bool {
	path, digest, ok := strings.Cut(ref, "@sha256:")
	if !ok || !sha.MatchString(digest) || len(path) > 255 {
		return false
	}
	parts := strings.Split(path, "/")
	if len(parts) < 2 || parts[len(parts)-1] != role {
		return false
	}
	registry, port, hasPort := strings.Cut(parts[0], ":")
	if !hostname(registry) || (!strings.Contains(registry, ".") && registry != "localhost" && !hasPort) {
		return false
	}
	if hasPort {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	for _, p := range parts[1:] {
		if !pathPart.MatchString(p) {
			return false
		}
	}
	return true
}
