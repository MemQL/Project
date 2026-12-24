package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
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
	// Features names the optional parts of MemQL/OS that the project turns
	// on, from the list below. Without it, all of them stay off.
	Features []string `json:"features,omitempty"`
	// HostedPipeline runs the steps that one package's repository declares,
	// each in a Job without a network, once the package's owner confirms a
	// run. What an operator applies for it is generated in deploy/pipelines,
	// with a page on how. Without it, the instance runs none.
	HostedPipeline *hostedPipeline `json:"hostedPipeline,omitempty"`
	// SignInEmail lets people sign in with a link sent by email, besides
	// their passkey. The instance's owner first connects the same Azure
	// resource, with its key, through MemQL/OS's os-deploy email-connection.
	// Until then the page offers an email that never arrives. Without the
	// setting, it offers passkeys only.
	SignInEmail *signInEmail `json:"signInEmail,omitempty"`
	// SalesReport shows the sales of one Shopify development store to the
	// people it names. A container beside the API reads them from the shop
	// every 15 minutes. An operator first puts the credentials of the shop's
	// app into the secret commerce-sandbox-reader, under the key credentials,
	// in the form that MemQL/OS's commerceapp/README.md gives. A new API node
	// waits for that secret. Without the setting, nobody sees any sales.
	SalesReport *salesReport `json:"salesReport,omitempty"`
	// Assistants lists the programs that may act for a person who approved
	// them, each with the fields of the engine's MEMQL_ASSISTANT_CLIENTS:
	//
	//	"assistants": [{"clientId": "https://assistant.example/client.json",
	//	  "redirectURIs": ["https://assistant.example/callback"],
	//	  "name": "Helper", "assistant": "helper"}]
	//
	// With an entry, the instance takes that list, and assistants work at
	// https://api.<domain>/mcp. Add it only once every node of the instance
	// runs a release that knows assistants: an older one refuses them. Taking
	// the list out switches them off. Before the instance goes back to an
	// older release, let people end their connections, on a page that is there
	// only while assistants are on, and then take the list out.
	Assistants []assistantClient `json:"assistants,omitempty"`
}

// assistantClient is one entry, in the engine's own words. name is what a page
// calls it, and may be left out. assistant is its label.
type assistantClient struct {
	ClientID     string   `json:"clientId"`
	RedirectURIs []string `json:"redirectURIs"`
	Name         string   `json:"name,omitempty"`
	Assistant    string   `json:"assistant"`
}

type hostedPipeline struct {
	Package string `json:"package"` // its ID, as in v1:deployables:package:<ID>
	Image   string `json:"image"`   // what every step runs in, by digest
}

type signInEmail struct {
	From     string `json:"from"`     // an address the resource may send from
	Endpoint string `json:"endpoint"` // the resource's, in Azure Communication Services
}

type salesReport struct {
	Store   string   `json:"developmentStore"` // ACCOUNT/STORE/SHOP.myshopify.com
	Readers []string `json:"readers"`          // the SHA-256 of ACCOUNT/USER, for each person
}

var (
	label    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	part     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	pathPart = regexp.MustCompile(`^[a-z0-9]+([._-][a-z0-9]+)*$`)
	sha      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// resourceName is a Kubernetes object name: DNS labels joined by dots.
	resourceName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)
	// packageID and jobImage are the forms MemQL/OS accepts for a pipeline.
	packageID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
	jobImage  = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(:[0-9]+)?(/[a-z0-9]+([._-][a-z0-9]+)*)+@sha256:[a-f0-9]{64}$`)
	// sender is a plain email address, and mailEndpoint the form MemQL/OS
	// accepts for the service that sends sign-in links.
	sender       = regexp.MustCompile(`^[a-zA-Z0-9_-]+(\.[a-zA-Z0-9_-]+)*@([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	mailEndpoint = regexp.MustCompile(`^https://[a-z0-9-]+(\.[a-z0-9-]+)?\.communication\.azure\.com$`)
	// shop is a store as MemQL/OS names it for the sales report.
	shop = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}/[a-zA-Z0-9_-]{1,128}/[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.myshopify\.com$`)
	// assistantLabel is the engine's form of an assistant's label.
	assistantLabel = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
)

// A feature is an optional part of MemQL/OS, off until a project names it.
type feature struct {
	name  string // in project.json
	key   string // its switch, on the API
	sites bool   // the sites node reads the switch too
	needs string // the feature without which it does nothing
}

// The SQL files named here are in MemQL/OS, with a page beside them. Install a
// feature's tables before turning it on.
var features = []feature{
	// Counts the requests to the public sites. Its table is in
	// deployables/health/schema.sql.
	{"publicRequestHealth", "MEMQL_PUBLIC_REQUEST_HEALTH", true, ""},
	// Counts visitors who agreed to it. Its table is in
	// deployables/health/audience.sql. Settle first what a site may collect
	// and how long that is kept.
	{"consentedAudience", "MEMQL_CONSENTED_AUDIENCE", true, "publicRequestHealth"},
	// Sends inference requests to paired machines. Makes its own tables.
	{"fleet", "MEMQL_FLEET", true, ""},
	// Offers changes on the generated pages, which only show things without it.
	{"generatedChanges", "MEMQL_GENERATED_CHANGES", false, ""},
	// Lets merchants work on product reviews. Its tables are in
	// deployables/reviews.sql. The sites node stays without the switch: there
	// it would let the sites show them.
	{"productReviews", "MEMQL_PRODUCT_REVIEWS", false, ""},
	// Suggests changes to the interface's look, through Fleet.
	{"fleetPreview", "MEMQL_FLEET_PREVIEW", false, "fleet"},
}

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

// longestLine is the longest line that Kustomize reads from an env file. It
// drops a longer one without saying so.
const longestLine = 64<<10 - 1

// altered reports whether Kustomize would change or drop the character on its
// way to a node, or fail on it.
func altered(r rune) bool {
	return unicode.IsControl(r) || r == 0xfffe || r == 0xffff
}

// parseAssistants refuses what a node would refuse when it starts, and what
// would not reach it as written. The rules for a node are the engine's,
// repeated here: the generator does not depend on it.
// operator is the client that the instance registers itself.
func parseAssistants(raw []byte, operator string) ([]assistantClient, error) {
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil {
		return nil, errors.New("expected assistants to be a list")
	}
	var list []assistantClient
	for i, entry := range entries {
		var c assistantClient
		bad := func(field, why string, args ...any) ([]assistantClient, error) {
			return nil, fmt.Errorf("assistants[%d]%s: "+why, append([]any{i, field}, args...)...)
		}
		if !fields(entry, map[string]any{"clientId": &c.ClientID, "redirectURIs": &c.RedirectURIs, "name": &c.Name, "assistant": &c.Assistant}) {
			return bad("", "expected clientId, redirectURIs, name and assistant, each at most once, and nothing else")
		}
		for _, f := range []struct {
			field  string
			values []string
		}{{".clientId", []string{c.ClientID}}, {".redirectURIs", c.RedirectURIs}, {".name", []string{c.Name}}, {".assistant", []string{c.Assistant}}} {
			for _, v := range f.values {
				if at := strings.IndexFunc(v, altered); at >= 0 {
					r, _ := utf8.DecodeRuneInString(v[at:])
					return bad(f.field, "%q has the character %U, which would not reach a node as written", v, r)
				}
			}
		}
		switch {
		case c.ClientID == "":
			return bad(".clientId", "expected the client's ID")
		case c.ClientID == operator:
			return bad(".clientId", "%q is the instance's registered client, which is no assistant", c.ClientID)
		case slices.ContainsFunc(list, func(o assistantClient) bool { return o.ClientID == c.ClientID }):
			return bad(".clientId", "%q is listed twice", c.ClientID)
		case !assistantLabel.MatchString(c.Assistant):
			return bad(".assistant", "expected a label: a lowercase letter, then at most 31 lowercase letters, digits or hyphens")
		case len(c.RedirectURIs) == 0:
			return bad(".redirectURIs", "expected a callback")
		}
		for _, callback := range c.RedirectURIs {
			u, err := url.Parse(callback)
			switch {
			case strings.Contains(callback, "*"):
				return bad(".redirectURIs", "%q has a wildcard: list every callback", callback)
			case err != nil || u.Hostname() == "" || u.Scheme != "https" && !(u.Scheme == "http" && slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, strings.ToLower(u.Hostname()))):
				return bad(".redirectURIs", "%q must be an https URL (http only on localhost, 127.0.0.1 and [::1])", callback)
			case u.User != nil || strings.Contains(callback, "#"):
				return bad(".redirectURIs", "%q must have no user or fragment", callback)
			}
		}
		list = append(list, c)
	}
	line, err := settings{Assistants: list}.AssistantClients()
	if err != nil {
		return nil, err
	}
	if n := len("MEMQL_ASSISTANT_CLIENTS=" + line); n > longestLine {
		return nil, fmt.Errorf("assistants: the list makes a line of %d bytes, and Kustomize reads at most %d", n, longestLine)
	}
	return list, nil
}

// AssistantClients is the list as the engine reads it, on one line.
func (s settings) AssistantClients() (string, error) {
	raw, err := json.Marshal(s.Assistants)
	return string(raw), err
}

func parseSettings(raw []byte) (settings, error) {
	var s settings
	var issuer, class, network *string
	var pipeline, email, report, assistants json.RawMessage
	if !fields(raw, map[string]any{
		"namespace": &s.Namespace, "domain": &s.Domain,
		"repository": &s.Repository, "revision": &s.Revision, "operatorClient": &s.Operator,
		"customDomainIssuer": &issuer, "ingressClass": &class, "buildNetwork": &network,
		"features": &s.Features, "hostedPipeline": &pipeline, "signInEmail": &email, "salesReport": &report,
		"assistants": &assistants,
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
	for i, name := range s.Features {
		n := slices.IndexFunc(features, func(f feature) bool { return f.name == name })
		if n < 0 || slices.Contains(s.Features[:i], name) {
			return settings{}, fmt.Errorf("unknown or repeated feature %q", name)
		}
		if needs := features[n].needs; needs != "" && !slices.Contains(s.Features, needs) {
			return settings{}, fmt.Errorf("the feature %s needs %s", name, needs)
		}
	}
	if !label.MatchString(s.Namespace) || s.Namespace == "argocd" || s.Namespace == "default" || strings.HasPrefix(s.Namespace, "kube-") {
		return settings{}, errors.New("expected a dedicated namespace")
	}
	if pipeline != nil {
		p := &hostedPipeline{}
		if !fields(pipeline, map[string]any{"package": &p.Package, "image": &p.Image}) || !packageID.MatchString(p.Package) || !jobImage.MatchString(p.Image) {
			return settings{}, errors.New("expected the hosted pipeline's package ID and image, by digest")
		}
		if !slices.Contains(s.Features, "generatedChanges") {
			return settings{}, errors.New("the hosted pipeline needs the feature generatedChanges")
		}
		if !label.MatchString(s.Namespace + "-jobs") {
			return settings{}, errors.New("expected a shorter namespace: the pipeline's Jobs run in one with -jobs added")
		}
		s.HostedPipeline = p
	}
	if email != nil {
		e := &signInEmail{}
		if !fields(email, map[string]any{"from": &e.From, "endpoint": &e.Endpoint}) || !sender.MatchString(e.From) || !mailEndpoint.MatchString(e.Endpoint) {
			return settings{}, errors.New("expected the sign-in email's sender address and Azure endpoint, and nothing else")
		}
		s.SignInEmail = e
	}
	if report != nil {
		r := &salesReport{}
		if !fields(report, map[string]any{"developmentStore": &r.Store, "readers": &r.Readers}) || !shop.MatchString(r.Store) || len(r.Readers) == 0 || slices.ContainsFunc(r.Readers, func(d string) bool { return !sha.MatchString(d) }) {
			return settings{}, errors.New("expected the sales report's development store and the digests of its readers, and nothing else")
		}
		s.SalesReport = r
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
	if assistants != nil {
		if s.Assistants, err = parseAssistants(assistants, s.Operator); err != nil {
			return settings{}, err
		}
	}
	return s, nil
}

// Switches lists the switches of the project's features that a node reads.
func (s settings) Switches(node string) (on []string) {
	for _, f := range features {
		if slices.Contains(s.Features, f.name) && (node == "api" || node == "sites" && f.sites) {
			on = append(on, f.key)
		}
	}
	return on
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
