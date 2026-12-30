package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestTeamPlaceOf(t *testing.T) {
	if _, ok := teamPlaceOf(1818); ok {
		t.Error("a game's own server was taken for a Team Create server")
	}

	if place, ok := teamPlaceOf(teamFrom + 1818); !ok || place != 1818 {
		t.Errorf("got place %d, %t", place, ok)
	}

	if idToPort(teamFrom+1818) == idToPort(1818) {
		t.Error("a game and its Team Create server have the same port")
	}
}

func TestComposeTeamScript(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/studio/teamcreate/42/file" {
			w.Write([]byte("<roblox!draft"))

			return
		}

		w.Write([]byte(serveLoadscript))
	}))

	defer site.Close()

	o := testOrbiter(t)
	o.cfg.SiteURL = site.URL

	if _, _, err := o.composeHostScript(teamFrom + 42); err == nil {
		t.Fatal("a Team Create server was made without RCC_TEAM_EXE")
	}

	o.cfg.TeamExe = filepath.Join(t.TempDir(), "RCCService.exe")

	writeRCCDir(t, o.cfg.TeamExe)

	script, kind, err := o.composeHostScript(teamFrom + 42)
	if err != nil {
		t.Fatal(err)
	}

	if kind != kindTeam {
		t.Errorf("got kind %q", kind)
	}

	if left := regexp.MustCompile(`\b_[A-Z][A-Z_]+\b`).FindString(script); left != "" {
		t.Errorf("%s was not filled in", left)
	}

	if !strings.Contains(script, "local place = 42\n") {
		t.Error("the script has another place")
	}
}

func TestComposePlayTest(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/studio/playtest/42/file":
			w.Write([]byte("<roblox!snapshot"))
		case "/game/42/serve":
			w.Write([]byte(serveLoadscript))
		default:
			http.NotFound(w, r)
		}
	}))

	defer site.Close()

	o := testOrbiter(t)
	o.cfg.SiteURL = site.URL
	o.cfg.HostExe = filepath.Join(t.TempDir(), "RCCService.exe")
	writeRCCDir(t, o.cfg.HostExe)

	script, kind, err := o.composeHostScript(testFrom + 42)
	if err != nil {
		t.Fatal(err)
	}

	if kind != kindHost {
		t.Errorf("got kind %q", kind)
	}

	for _, want := range []string{"game:SetPlaceID(42, false)", "name = player.Name, place = 8000006292,", "8000006292.rbxl"} {
		if !strings.Contains(script, want) {
			t.Errorf("the script has no %q", want)
		}
	}

	if _, ok := teamPlaceOf(testFrom + 42); ok {
		t.Error("a play test was taken for a Team Create server")
	}
}
