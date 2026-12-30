package model_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const typesFile = "web/src/api/types.ts"

// The TypeScript types must be what tygo makes of these structs now.
func TestTypeScriptTypesAreUpToDate(t *testing.T) {
	const root = "../.."
	settings, err := os.ReadFile(filepath.Join(root, "tygo.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(settings), typesFile) != 1 {
		t.Fatalf("tygo.yaml must name %s once", typesFile)
	}
	fresh, config := filepath.Join(t.TempDir(), "types.ts"), filepath.Join(t.TempDir(), "tygo.yaml")
	if err := os.WriteFile(config, []byte(strings.Replace(string(settings), typesFile, fresh, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("go", "tool", "tygo", "generate", "--config", config)
	command.Dir = root
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want, err := os.ReadFile(fresh)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, typesFile))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s is stale: run make types", typesFile)
	}
}
