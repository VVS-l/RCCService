package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveContentFileWritesAndReplaces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "content")

	if err := saveContentFile(dir, yearsFile, []byte("first")); err != nil {
		t.Fatal(err)
	}

	if err := saveContentFile(dir, yearsFile, []byte("second")); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(dir, yearsFile))
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != "second" {
		t.Fatalf("got %q, want %q", got, "second")
	}

	if _, err := os.Stat(filepath.Join(dir, yearsFile+".tmp")); !os.IsNotExist(err) {
		t.Fatalf("temporary file left behind: %v", err)
	}
}

func TestHostRCCExePrefersTheHostExe(t *testing.T) {
	hostExe := filepath.Join(t.TempDir(), "rcc-host", "RCCService.exe")
	writeRCCDir(t, hostExe)

	got, err := hostRCCExe(hostExe)
	if err != nil || got != hostExe {
		t.Fatalf("hostRCCExe = %q, %v, want %q", got, err, hostExe)
	}
}

func TestHostScriptRunsTheYearsAsAGameScript(t *testing.T) {
	for _, want := range []string{
		`game:GetObjects("rbxasset://jaryears.rbxmx")`,
		`runner.Name = "JARYearRunner"`,
		`runner.Parent = sps`,
	} {
		if !strings.Contains(rccHostScript, want) {
			t.Errorf("host script is missing %q", want)
		}
	}
	if strings.Contains(rccHostScript, "JARYearPackages") {
		t.Error("host script still puts the years into RobloxReplicatedStorage")
	}
}
