package main

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const (
	helperClient   = "https://assistant.example/client.json"
	helperCallback = "https://assistant.example/callback"
	helperEntry    = `{"clientId":"` + helperClient + `","redirectURIs":["` + helperCallback + `"],"name":"Helper","assistant":"helper"}`
)

func withAssistants(list string) string {
	return strings.Replace(config, "{", `{"assistants":`+list+`,`, 1)
}

// What the engine refuses when a node starts is refused when the project is
// rendered, and the refusal says which entry and which field. The cases are
// the engine's own.
func TestAssistantsSetting(t *testing.T) {
	entry := func(old, new string) string { return "[" + strings.Replace(helperEntry, old, new, 1) + "]" }
	callback := func(uri string) string {
		return entry(`["`+helperCallback+`"]`, `["`+helperCallback+`","`+uri+`"]`)
	}
	label := func(l string) string { return entry(`"assistant":"helper"`, `"assistant":`+l) }

	good := []string{
		`[]`,
		"[" + helperEntry + "]",
		entry(`"name":"Helper",`, ""),
		entry(`["`+helperCallback+`"]`, `["http://127.0.0.1/callback","http://localhost/callback","http://[::1]/callback","http://LOCALHOST:8123/callback"]`),
		label(`"a"`), label(`"helper-2"`), label(`"` + strings.Repeat("a", 32) + `"`),
		"[" + helperEntry + "," + strings.Replace(helperEntry, "client.json", "other.json", 1) + "]",
	}
	for _, list := range good {
		if _, err := parseSettings([]byte(withAssistants(list))); err != nil {
			t.Errorf("refused %s: %v", list, err)
		}
	}

	bad := map[string]string{} // list to what the refusal has to say
	for _, l := range []string{`""`, `"Helper"`, `"9x"`, `"-a"`, `"has space"`, `"helper\n"`, `"` + strings.Repeat("a", 33) + `"`} {
		bad[label(l)] = "assistants[0].assistant"
	}
	bad[entry(`,"assistant":"helper"`, "")] = "assistants[0].assistant"
	bad[entry(`"clientId":"`+helperClient+`",`, "")] = "assistants[0].clientId"
	bad[entry(`"`+helperClient+`"`, `""`)] = "assistants[0].clientId"
	bad[entry(`"redirectURIs":["`+helperCallback+`"],`, "")] = "assistants[0].redirectURIs"
	bad[entry(`["`+helperCallback+`"]`, `[]`)] = "assistants[0].redirectURIs"
	for _, uri := range []string{
		"", "http://assistant.example/callback", "assistant:/callback", "/callback", "https:///callback",
		"https://assistant.example/%zz", "https://user@assistant.example/callback",
		"https://assistant.example/callback#part", "https://assistant.example/callback#",
		"https://assistant.example/*", "http://127.0.0.2/callback", "http://localhost.example/callback",
		"ftp://localhost/callback",
	} {
		bad[callback(uri)] = "assistants[0].redirectURIs"
	}
	// The second entry is the one at fault, whatever label it has.
	for _, second := range []string{helperEntry, strings.Replace(helperEntry, `"assistant":"helper"`, `"assistant":"other"`, 1)} {
		bad["["+helperEntry+","+second+"]"] = "assistants[1].clientId"
	}
	// The instance's own registered client.
	bad[entry(`"`+helperClient+`"`, `"memql-operator"`)] = "assistants[0].clientId"
	// Anything that is not the four fields, each once.
	for _, list := range []string{
		entry("{", `{"maxActiveSessions":-1,`), entry("{", `{"assistant":"helper",`), entry("clientId", "clientID"),
		entry(`"Helper"`, `null`), entry(`"Helper"`, `1`), entry(`["`+helperCallback+`"]`, `"`+helperCallback+`"`),
		`[null]`, `["helper"]`,
	} {
		bad[list] = "assistants[0]"
	}
	for _, list := range []string{`{}`, helperEntry, `"helper"`} {
		bad[list] = "assistants"
	}
	for list, want := range bad {
		if _, err := parseSettings([]byte(withAssistants(list))); err == nil {
			t.Errorf("accepted %s", list)
		} else if !strings.Contains(err.Error(), want) {
			t.Errorf("refused %s with %q, which does not name %s", list, err, want)
		}
	}

	// null is refused as it is for every setting.
	if _, err := parseSettings([]byte(withAssistants(`null`))); err == nil {
		t.Error("accepted null")
	}

	// The operator's client goes by the name the project gives it.
	named := strings.Replace(withAssistants(entry(`"`+helperClient+`"`, `"ops"`)), "{", `{"operatorClient":"ops",`, 1)
	if _, err := parseSettings([]byte(named)); err == nil || !strings.Contains(err.Error(), "assistants[0].clientId") {
		t.Errorf("the operator's client as an assistant: %v", err)
	}
}

func TestNothingChangesWithoutAssistants(t *testing.T) {
	without, out := rendered(t, config)
	empty, _ := rendered(t, withAssistants(`[]`))
	if !reflect.DeepEqual(without, empty) {
		t.Error("an empty list renders something else than no list")
	}
	if strings.Contains(string(out), "ASSISTANT") {
		t.Error("an assistant setting is there without the list")
	}
	if !strings.HasSuffix(string(without["deploy/k8s/config.env"]), "\nMEMQL_CUSTOM_DOMAIN_INGRESS_CLASS=\n") {
		t.Errorf("config.env ends otherwise:\n%s", without["deploy/k8s/config.env"])
	}
}

// Kustomize alters or drops some characters on the way to a node, and an
// altered callback stops the node when it starts.
func TestCharactersThatWouldNotComeThrough(t *testing.T) {
	for _, r := range []rune{0, '\t', '\n', 0x1f, 0x7f, 0x80, 0x85, 0x9f, 0xfffe, 0xffff} {
		// As JSON writes it, so that the project file itself stays readable.
		escape := fmt.Sprintf(`\u%04x`, r)
		for field, old := range map[string]string{
			"clientId": "client.json", "redirectURIs": "assistant.example/callback", "name": "Helper", "assistant": `"helper`,
		} {
			list := "[" + strings.Replace(helperEntry, old, old+escape, 1) + "]"
			want := "assistants[0]." + field
			if _, err := parseSettings([]byte(withAssistants(list))); err == nil {
				t.Errorf("accepted %s", list)
			} else if !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), fmt.Sprintf("U+%04X", r)) {
				t.Errorf("refused %s with %q, which does not name %s and the character", list, err, want)
			}
		}
	}
	// The neighbours of those ranges come through.
	list := "[" + strings.Replace(helperEntry, "Helper", `a \u0020\u007e\u00a0\ufffd b`, 1) + "]"
	if _, err := parseSettings([]byte(withAssistants(list))); err != nil {
		t.Errorf("refused %s: %v", list, err)
	}
}

// Kustomize reads an env file line by line, and drops a line that is too long
// for it without saying so.
func TestAListTooLongForItsLine(t *testing.T) {
	const most = 65535
	entry := func(name string) string { return "[" + strings.Replace(helperEntry, "Helper", name, 1) + "]" }
	rest := len("MEMQL_ASSISTANT_CLIENTS=") + len(entry("")) // the line without the name
	longest := strings.Repeat("a", most-rest)

	f, out := rendered(t, withAssistants(entry(longest)))
	if !strings.Contains(string(out), longest) {
		t.Errorf("the longest list did not come through; config.env is %d bytes", len(f["deploy/k8s/config.env"]))
	}
	// A letter that JSON writes as an escape counts as what stands in the line.
	for _, name := range []string{longest + "a", longest[1:] + "é", longest[1:] + "<"} {
		_, err := parseSettings([]byte(withAssistants(entry(name))))
		if err == nil {
			t.Errorf("accepted a name of %d bytes", len(name))
		} else if !strings.Contains(err.Error(), "assistants") || !strings.Contains(err.Error(), "65535") {
			t.Errorf("refused with %q, which does not give the limit", err)
		}
	}
}

// The list stands on one line of an env file. A node has to get the letters
// that were written, and both the sign-in node and the API node get them.
func TestAssistantsReachTheSignInAndAPINodes(t *testing.T) {
	const name = `Hélper "one" = two # 'three' $(FOUR) \five <&>`
	quoted, err := json.Marshal(name)
	if err != nil {
		t.Fatal(err)
	}
	list := "[" + strings.Replace(helperEntry, `"Helper"`, string(quoted), 1) + "]"
	// The list may be written over several lines in project.json.
	_, out := rendered(t, withAssistants(strings.ReplaceAll(list, ",", ",\n  ")))

	var configName string
	var data map[string]string
	for docs := yaml.NewDecoder(strings.NewReader(string(out))); ; {
		var obj struct {
			Kind     string
			Metadata struct{ Name string }
			Data     map[string]string
		}
		if err := docs.Decode(&obj); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if obj.Kind == "ConfigMap" && strings.HasPrefix(obj.Metadata.Name, "instance-config-") {
			configName, data = obj.Metadata.Name, obj.Data
		}
	}
	if want := "https://api.demo.example.test/mcp"; data["MEMQL_ASSISTANT_DOOR_URL"] != want {
		t.Errorf("door: got %q, expected %q", data["MEMQL_ASSISTANT_DOOR_URL"], want)
	}
	var got []map[string]any
	if err := json.Unmarshal([]byte(data["MEMQL_ASSISTANT_CLIENTS"]), &got); err != nil {
		t.Fatalf("the list %q: %v", data["MEMQL_ASSISTANT_CLIENTS"], err)
	}
	want := []map[string]any{{"clientId": helperClient, "redirectURIs": []any{helperCallback}, "name": name, "assistant": "helper"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("list: got %v, expected %v", got, want)
	}
	// The name of the ConfigMap changes with its content, so a node whose
	// Deployment names it restarts when the list does.
	for node, doc := range nodes(t, out) {
		if (node == "identity" || node == "api") && !strings.Contains(doc, fmt.Sprintf("envFrom:\n        - configMapRef:\n            name: %s\n", configName)) {
			t.Errorf("%s does not take its settings from %s", node, configName)
		}
	}
}
