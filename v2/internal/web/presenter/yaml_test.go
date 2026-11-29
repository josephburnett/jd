package presenter

import (
	"strings"
	"testing"

	jd "github.com/josephburnett/jd/v2"
)

func TestJsonOutput(t *testing.T) {
	n, err := jd.ReadYamlString("a: [1, 2]\n")
	if err != nil {
		t.Fatal(err)
	}
	out, err := jsonOutput(n)
	if err != nil || out != `{"a":[1,2]}` {
		t.Errorf("jsonOutput = %v %v", out, err)
	}
	// A key which is not a string is an error and not a conversion.
	n, err = jd.ReadYamlString("100001: hello\n")
	if err != nil {
		t.Fatal(err)
	}
	_, err = jsonOutput(n)
	if err == nil || !strings.Contains(err.Error(), "mapping key 100001 is not a string") {
		t.Errorf("jsonOutput error = %v", err)
	}
	// An empty document is empty output.
	n, _ = jd.ReadYamlString("")
	out, err = jsonOutput(n)
	if err != nil || out != "" {
		t.Errorf("jsonOutput = %q %v", out, err)
	}
}
