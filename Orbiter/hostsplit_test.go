package main

import (
	"os"
	"path/filepath"
	"testing"
)

// writeRCCDir writes a fake RCCService.exe at path with its sibling DLLs, so resolveRCCExe accepts it.
func writeRCCDir(t *testing.T, path string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	for _, dll := range rccDLLs {
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), dll), []byte{'M', 'Z'}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadConfigHostExeAndLoopbackHost(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		cfg, err := loadConfig(envOf(validEnv()))
		if err != nil {
			t.Fatalf("valid env rejected: %v", err)
		}

		if cfg.HostExe != "" {
			t.Errorf("HostExe = %q, want empty by default", cfg.HostExe)
		}

		if cfg.LoopbackHost != "127.0.0.1" {
			t.Errorf("LoopbackHost = %q, want 127.0.0.1 by default", cfg.LoopbackHost)
		}
	})
	t.Run("overrides", func(t *testing.T) {
		env := validEnv()
		env["RCC_HOST_EXE"] = "/srv/rcc-0271/RCCService.exe"
		env["RCC_LOOPBACK_HOST"] = "assetgame.roblox.com"

		cfg, err := loadConfig(envOf(env))
		if err != nil {
			t.Fatalf("valid env rejected: %v", err)
		}

		if cfg.HostExe != "/srv/rcc-0271/RCCService.exe" {
			t.Errorf("HostExe = %q, want the configured path", cfg.HostExe)
		}

		if cfg.LoopbackHost != "assetgame.roblox.com" {
			t.Errorf("LoopbackHost = %q, want the configured host", cfg.LoopbackHost)
		}
	})
}

func TestExeForSelectsHostExeForHostJobsOnly(t *testing.T) {
	// a default exe in the working directory, for render jobs and the fallback
	t.Chdir(t.TempDir())
	writeRCCDir(t, exePathHere)

	// a separate, version-matched host exe
	hostExe := filepath.Join(t.TempDir(), "rcc-host", "RCCService.exe")
	writeRCCDir(t, hostExe)

	p := &pool{hostExe: hostExe}

	if got, err := p.exeFor("host"); err != nil || got != hostExe {
		t.Errorf("exeFor(host) = %q, %v, want the host exe %q", got, err, hostExe)
	}

	if got, err := p.exeFor("render"); err != nil || got != exePathHere {
		t.Errorf("exeFor(render) = %q, %v, want the default exe %q", got, err, exePathHere)
	}
}

func TestExeForFallsBackToDefaultWithoutHostExe(t *testing.T) {
	t.Chdir(t.TempDir())
	writeRCCDir(t, exePathHere)

	p := &pool{} // no host exe configured

	for _, kind := range []string{"host", "render"} {
		if got, err := p.exeFor(kind); err != nil || got != exePathHere {
			t.Errorf("exeFor(%s) = %q, %v, want the default exe %q", kind, got, err, exePathHere)
		}
	}
}

func TestHostpingURLHonoursLoopbackHost(t *testing.T) {
	orig := loopbackHost
	t.Cleanup(func() { loopbackHost = orig })

	loopbackHost = "127.0.0.1"
	if got, want := hostpingURL(42), "http://127.0.0.1:64990/hostping/42"; got != want {
		t.Errorf("hostpingURL = %q, want %q", got, want)
	}

	loopbackHost = "assetgame.roblox.com"
	if got, want := hostpingURL(42), "http://assetgame.roblox.com:64990/hostping/42"; got != want {
		t.Errorf("hostpingURL = %q, want %q", got, want)
	}
}

func TestR15GamesNeverShareAnRCC(t *testing.T) {
	host := &rccInstance{kind: kindHost, alive: true}
	r15 := &rccInstance{kind: kindR15, alive: true}
	p := &pool{maxJobs: 10, instances: []*rccInstance{host}}

	if got, ok := p.pickInstance(kindR15); ok {
		t.Errorf("an R15 game was given an RCC for %q", got.kind)
	}

	p.instances = []*rccInstance{r15}

	if got, ok := p.pickInstance(kindHost); ok {
		t.Errorf("an R6 game was given an RCC for %q", got.kind)
	}

	p.instances = []*rccInstance{host, r15}

	if got, _ := p.pickInstance(kindR15); got != r15 {
		t.Error("an R15 game was not given its own RCC")
	}

	if got, _ := p.pickInstance(kindHost); got != host {
		t.Error("an R6 game was not given its own RCC")
	}
}
