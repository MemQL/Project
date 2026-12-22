package main

import (
	"fmt"
	"strings"
	"testing"
)

const config = `{"namespace":"demo","domain":"demo.example.test","repository":"https://git.example.test/unit/demo.git","revision":"release/v1"}`

func TestSettings(t *testing.T) {
	if _, err := parseSettings([]byte(config)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", config + "{}", strings.Replace(config, "{", `{"unexpected":true,`, 1), strings.Replace(config, "{", `{"namespace":"other",`, 1), strings.Replace(config, "namespace", "Namespace", 1), strings.Replace(config, "{", `{"operatorClient":null,`, 1)} {
		if _, err := parseSettings([]byte(bad)); err == nil {
			t.Error("accepted invalid JSON settings")
		}
	}
	for good, invalid := range map[string][]string{
		`"demo"`:                                 {`"default"`, `"argocd"`, `"kube-system"`, `"kube-other"`, `"A"`, `"demo-"`, `"-demo"`, `"a.b"`, `"../demo"`, `""`, fmt.Sprintf("%q", strings.Repeat("a", 64))},
		"demo.example.test":                      {"example", "127.0.0.1", "*.example.test", "-bad.example.test", "good..test", "https://demo.example.test", "good.example.test:443", "foo.example.test\\n  x: y"},
		"https://git.example.test/unit/demo.git": {"http://git.example.test/a/b", "https://u:pass@git.example.test/a/b", "https://git.example.test/org/../b", "https://git.example.test/org/b?t=one", "https://git.example.test/org/b#secret", "https://git.example.test/org/b%2fmore"},
		"release/v1":                             {"main..other", "--help", "*", "HEAD~1", "/main", "main/", "a//b", "a/.b", "a.lock", "foo\\nsource: other"},
	} {
		for _, bad := range invalid {
			if _, err := parseSettings([]byte(strings.Replace(config, good, bad, 1))); err == nil {
				t.Errorf("accepted %q", bad)
			}
		}
	}
}

func TestCustomDomainIssuerSetting(t *testing.T) {
	s, err := parseSettings([]byte(config))
	if err != nil || s.CustomDomainIssuer != "" {
		t.Fatalf("unset issuer: %q, %v", s.CustomDomainIssuer, err)
	}
	with := func(value string) string { return strings.Replace(config, "{", `{"customDomainIssuer":`+value+`,`, 1) }
	s, err = parseSettings([]byte(with(`"acme-example.v2"`)))
	if err != nil || s.CustomDomainIssuer != "acme-example.v2" {
		t.Fatalf("issuer: %q, %v", s.CustomDomainIssuer, err)
	}
	for _, bad := range []string{`null`, `""`, `"Acme"`, `"-acme"`, `"acme-"`, `"acme_example"`, `"a..b"`, `"acme example"`, `"acme\nx: y"`, fmt.Sprintf("%q", strings.Repeat("a", 254)), `1`} {
		if _, err := parseSettings([]byte(with(bad))); err == nil {
			t.Errorf("accepted issuer %s", bad)
		}
	}
}

func TestIngressClassSetting(t *testing.T) {
	s, err := parseSettings([]byte(config))
	if err != nil || s.IngressClass != "" {
		t.Fatalf("unset class: %q, %v", s.IngressClass, err)
	}
	with := func(value string) string { return strings.Replace(config, "{", `{"ingressClass":`+value+`,`, 1) }
	s, err = parseSettings([]byte(with(`"internal.example"`)))
	if err != nil || s.IngressClass != "internal.example" {
		t.Fatalf("class: %q, %v", s.IngressClass, err)
	}
	for _, bad := range []string{`null`, `""`, `"Internal"`, `"-internal"`, `"internal-"`, `"internal_example"`, `"a..b"`, `"internal example"`, `"internal\nx: y"`, fmt.Sprintf("%q", strings.Repeat("a", 64)), fmt.Sprintf("%q", strings.Repeat("a.", 127)+"a"), `1`} {
		if _, err := parseSettings([]byte(with(bad))); err == nil {
			t.Errorf("accepted class %s", bad)
		}
	}
}

func TestBuildNetworkSetting(t *testing.T) {
	s, err := parseSettings([]byte(config))
	if err != nil || s.BuildNetwork != "none" {
		t.Fatalf("unset network: %q, %v", s.BuildNetwork, err)
	}
	with := func(value string) string { return strings.Replace(config, "{", `{"buildNetwork":`+value+`,`, 1) }
	s, err = parseSettings([]byte(with(`"npm-only"`)))
	if err != nil || s.BuildNetwork != "npm-only" {
		t.Fatalf("network: %q, %v", s.BuildNetwork, err)
	}
	for _, bad := range []string{`null`, `""`, `"host"`, `"bridge"`, `"default"`, `"container:other"`, `"a/b"`, `"-npm"`, `"npm only"`, `"npm\nx: y"`, `"npm\"x"`, `1`} {
		if _, err := parseSettings([]byte(with(bad))); err == nil {
			t.Errorf("accepted network %s", bad)
		}
	}
}

func TestFeaturesSetting(t *testing.T) {
	with := func(value string) string { return strings.Replace(config, "{", `{"features":`+value+`,`, 1) }
	for _, good := range []string{`[]`, `["fleet"]`, `["fleetPreview","fleet"]`, `["publicRequestHealth","consentedAudience"]`} {
		if _, err := parseSettings([]byte(with(good))); err != nil {
			t.Errorf("refused features %s: %v", good, err)
		}
	}
	// The last two do nothing without the feature they build on.
	for _, bad := range []string{`null`, `"fleet"`, `{"fleet":true}`, `[1]`, `[null]`, `[""]`, `["Fleet"]`, `["MEMQL_FLEET"]`, `["fleet","fleet"]`, `["fleetPreview"]`, `["consentedAudience","fleet"]`} {
		if _, err := parseSettings([]byte(with(bad))); err == nil {
			t.Errorf("accepted features %s", bad)
		}
	}
}

func TestHostedPipelineSetting(t *testing.T) {
	image := "registry.example.test:5000/unit/steps@sha256:" + strings.Repeat("a", 64)
	with := func(features, pipeline string) string {
		return strings.Replace(config, "{", `{"features":[`+features+`],"hostedPipeline":`+pipeline+`,`, 1)
	}
	good := `{"package":"shop","image":"` + image + `"}`
	project := with(`"generatedChanges"`, good)
	if _, err := parseSettings([]byte(project)); err != nil {
		t.Fatal(err)
	}
	// Nobody could confirm a run without the changes, and the Jobs run in a
	// namespace with a longer name.
	bad := []string{with("", good), with(`"fleet"`, good), strings.Replace(project, `"demo"`, `"`+strings.Repeat("a", 59)+`"`, 1)}
	for _, pipeline := range []string{
		`null`, `"shop"`, `{}`, `{"package":"shop"}`, `{"image":"` + image + `"}`,
		strings.Replace(good, "{", `{"pool":"builds",`, 1), strings.Replace(good, "shop", "", 1), strings.Replace(good, "shop", "../shop", 1),
		strings.Replace(good, "shop", "v1:deployables:package:shop", 1), strings.Replace(good, "shop", strings.Repeat("a", 129), 1),
		strings.Replace(good, "@sha256:", ":", 1), strings.Replace(good, "aaaa", "", 1), strings.Replace(good, "registry.example.test:5000/unit/", "", 1), strings.Replace(good, "unit", `un\"it`, 1),
	} {
		bad = append(bad, with(`"generatedChanges"`, pipeline))
	}
	for _, project := range bad {
		if _, err := parseSettings([]byte(project)); err == nil {
			t.Errorf("accepted %s", project)
		}
	}
}

func TestSignInEmailSetting(t *testing.T) {
	with := func(email string) string { return strings.Replace(config, "{", `{"signInEmail":`+email+`,`, 1) }
	good := `{"from":"no-reply@example.test","endpoint":"https://client.communication.azure.com"}`
	// Azure puts the region into the names of some resources.
	for _, email := range []string{good, strings.Replace(good, "client.", "client.europe.", 1), strings.Replace(good, "no-reply", "Shop.no_reply--1", 1)} {
		if _, err := parseSettings([]byte(with(email))); err != nil {
			t.Errorf("refused %s: %v", email, err)
		}
	}
	// The sign-in node doesn't start with half of it, or with a sender or an
	// endpoint in another form. The resource's key has no place here.
	bad := []string{
		`null`, `"no-reply@example.test"`, `{}`, `{"from":"no-reply@example.test"}`, `{"endpoint":"https://client.communication.azure.com"}`,
		strings.Replace(good, "{", `{"accessKey":"fixture",`, 1),
	}
	for _, from := range []string{"", " no-reply@example.test", "no-reply", "@example.test", "no-reply@", "no-reply@example", "no-reply@example.test.", ".no-reply@example.test", "no..reply@example.test", "a@b@example.test", "Shop <no-reply@example.test>", "no-reply@example.test,b@example.test", `no\"reply@example.test`, `no-reply@example.test\n`} {
		bad = append(bad, strings.Replace(good, "no-reply@example.test", from, 1))
	}
	for _, endpoint := range []string{"", " https://client.communication.azure.com", "http://client.communication.azure.com", "client.communication.azure.com", "https://communication.azure.com", "https://client.communication.azure.com/", "https://client.communication.azure.com:443", "https://client.communication.azure.com?a=b", "https://user@client.communication.azure.com", "https://client.communication.azure.com.example.test", "https://client-communication.azure.com", `https://client.communication.azure.com\n`} {
		bad = append(bad, strings.Replace(good, "https://client.communication.azure.com", endpoint, 1))
	}
	for _, email := range bad {
		if _, err := parseSettings([]byte(with(email))); err == nil {
			t.Errorf("accepted %s", email)
		}
	}
}

func TestSalesReportSetting(t *testing.T) {
	with := func(report string) string { return strings.Replace(config, "{", `{"salesReport":`+report+`,`, 1) }
	const store = "self/shop/example.myshopify.com"
	reader := strings.Repeat("a", 64)
	good := `{"developmentStore":"` + store + `","readers":["` + reader + `"]}`
	for _, report := range []string{good, strings.Replace(good, `"]`, `","`+strings.Repeat("0", 64)+`"]`, 1), strings.Replace(good, "self/shop/", "Unit-1/Shop_2/", 1)} {
		if _, err := parseSettings([]byte(with(report))); err != nil {
			t.Errorf("refused %s: %v", report, err)
		}
	}
	// One malformed reader would shut out all of them, and the shop's
	// credentials have no place here.
	bad := []string{
		`null`, `"` + store + `"`, `{}`, `{"developmentStore":"` + store + `"}`, `{"readers":["` + reader + `"]}`,
		strings.Replace(good, "{", `{"client_secret":"fixture",`, 1), strings.Replace(good, `["`+reader+`"]`, `[]`, 1), strings.Replace(good, `["`+reader+`"]`, `"`+reader+`"`, 1),
	}
	for _, other := range []string{"", "self/someone", reader[1:], reader + "a", strings.ToUpper(reader), reader + "," + reader, " " + reader, reader + `\n`} {
		bad = append(bad, strings.Replace(good, `"]`, `","`+other+`"]`, 1))
	}
	for _, other := range []string{
		"", "self/shop", "example.myshopify.com", "self/example.myshopify.com", "self//example.myshopify.com", "/shop/example.myshopify.com", store + "/", "a/" + store, " " + store, store + `\n`,
		"v1:accounts:account:self/shop/example.myshopify.com", strings.Repeat("a", 129) + "/shop/example.myshopify.com", "self/" + strings.Repeat("a", 129) + "/example.myshopify.com", `self/sh\"op/example.myshopify.com`,
		"self/shop/example.test", "self/shop/myshopify.com", "self/shop/.myshopify.com", "self/shop/-a.myshopify.com", "self/shop/a.b.myshopify.com", "self/shop/Example.myshopify.com", "self/shop/example-myshopify.com", "self/shop/example.myshopify.com.example.test",
	} {
		bad = append(bad, strings.Replace(good, store, other, 1))
	}
	for _, report := range bad {
		if _, err := parseSettings([]byte(with(report))); err == nil {
			t.Errorf("accepted %s", report)
		}
	}
}

func TestRequireFullDigestReceipt(t *testing.T) {
	var sections []string
	for _, group := range []string{"engine", "os"} {
		roles := []string{"api", "identity", "database"}
		if group == "os" {
			roles = []string{"api", "identity", "sites", "workbench"}
		}
		var images []string
		for i, name := range roles {
			images = append(images, fmt.Sprintf(`"%s":"registry.example.test:5000/project/%s-%s@sha256:%064x"`, name, group, name, i+1))
		}
		sections = append(sections, fmt.Sprintf(`"%s":{%s}`, group, strings.Join(images, ",")))
	}
	raw := "{" + strings.Join(sections, ",") + "}"
	if _, err := parsePins([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"{}", raw + "{}", strings.Replace(raw, `"api"`, `"Api"`, 1),
		strings.Replace(raw, "os-sites@", "os-api@", 1),
		strings.Replace(raw, "engine-api@", "engine-api:latest@", 1),
		strings.Replace(raw, "@sha256:", "@sha512:", 1),
		strings.Replace(raw, "@sha256:0", "@sha256:", 1),
		strings.Replace(raw, "registry.", "credentials@registry.", 1),
		strings.Replace(raw, "registry.", "https://registry.", 1),
		strings.Replace(raw, "/project/", "/../", 1),
		strings.Replace(raw, `"os":{`, `"os":{"sites":"bad",`, 1),
		strings.Replace(raw, `"os":{`, `"os":{"extra":"also bad",`, 1),
	} {
		if _, err := parsePins([]byte(bad)); err == nil {
			t.Errorf("accepted invalid receipt")
		}
	}
}
