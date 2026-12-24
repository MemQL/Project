package main

import (
	"bytes"
	"io"
	"testing"

	"go.yaml.in/yaml/v3"
)

// A node that is told to stop finishes what it has in hand and tells the other
// nodes. Kubernetes kills it after 30 seconds when a Deployment says nothing.
// Every Deployment counts, so that one added later is held to this too.
func TestEveryNodeHasAMinuteToEnd(t *testing.T) {
	_, out := rendered(t, config)
	found := 0
	for docs := yaml.NewDecoder(bytes.NewReader(out)); ; {
		var obj struct {
			Kind     string
			Metadata struct{ Name string }
			Spec     struct {
				Template struct {
					Spec struct {
						Grace int `yaml:"terminationGracePeriodSeconds"`
					}
				}
			}
		}
		if err := docs.Decode(&obj); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if obj.Kind != "Deployment" {
			continue
		}
		found++
		if grace := obj.Spec.Template.Spec.Grace; grace != 60 {
			t.Errorf("%s has %d seconds to end, expected 60 (0 is unset)", obj.Metadata.Name, grace)
		}
	}
	if found == 0 {
		t.Fatal("found no Deployment")
	}
}
