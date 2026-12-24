package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// serveLoadscript is the part of the Site's serve loadscript the host script reads
const serveLoadscript = `local url = "http://" .. "www.mercs.dev"
Visit:SetPing("https://www.mercs.dev/game/serverpresence?ticket=abc123", 30)`

// placeholders every host script must have filled in
var hostPlaceholders = []string{
	"_BASE_URL",
	"_PLACE_ID",
	"_MAP_LOCATION",
	"_SERVER_PORT",
	"_PRESENCE_PING",
	"_HOSTPING_URL",
	"_ABUSE_REPORT_URL",
	"_CHATLOG_URL",
	"_GAMESERVER_KEY",
	"_JOIN_VERIFY",
	"_R15",
}

func TestComposeHostScriptFailsWhenTheSiteDoes(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))

	defer site.Close()

	o := testOrbiter(t)
	o.cfg.SiteURL = site.URL

	if _, _, err := o.composeHostScript(42); err == nil || !strings.Contains(err.Error(), "fetch serve script") {
		t.Errorf("composeHostScript error = %v, want a fetch serve script error", err)
	}
}

func TestComposeHostScriptFetchesAndFills(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/game/42/serve" {
			http.NotFound(w, r)
			return
		}

		w.Write([]byte(serveLoadscript))
	}))

	defer site.Close()

	o := testOrbiter(t)
	o.cfg.SiteURL = site.URL

	script, kind, err := o.composeHostScript(42)
	if err != nil {
		t.Fatal(err)
	}

	if kind != kindHost {
		t.Errorf("kind = %q, want %q", kind, kindHost)
	}

	if !strings.Contains(script, `game:Load("http://www.mercs.dev/asset/?id=42")`) {
		t.Errorf("composed script does not load the serve script's map")
	}

	for _, p := range hostPlaceholders {
		if strings.Contains(script, p) {
			t.Errorf("%s was left in the composed host script", p)
		}
	}
}

func TestComposeHostScriptSendsR15GamesToTheirOwnRCC(t *testing.T) {
	marker := "true"
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/game/42/serve" {
			http.NotFound(w, r)
			return
		}

		w.Write([]byte(serveLoadscript + "\n-- JAR:R15=" + marker + "\n"))
	}))

	defer site.Close()

	r15Exe := filepath.Join(t.TempDir(), "RCCService.exe")
	writeRCCDir(t, r15Exe)

	o := testOrbiter(t)
	o.cfg.SiteURL = site.URL

	for _, test := range []struct{ name, exe, marker, kind, r15 string }{
		{"an R15 game", r15Exe, "true", kindR15, "true"},
		{"an R6 game", r15Exe, "false", kindHost, "false"},
		{"no R15 program set", "", "true", kindHost, "false"},
		{"R15 program missing", r15Exe + ".gone", "true", kindHost, "false"},
	} {
		o.cfg.R15Exe, marker = test.exe, test.marker

		script, kind, err := o.composeHostScript(42)
		if err != nil {
			t.Fatal(err)
		}

		if kind != test.kind || !strings.Contains(script, "if "+test.r15+" then pcall(function() ContentProvider:SetBaseUrl(\"https://") {
			t.Errorf("%s: kind = %q, or its script has the wrong R15 setting", test.name, kind)
		}
	}
}

func TestHostScriptFallsBackToDomain(t *testing.T) {
	if script := hostScriptFor(config{
		Domain: "fallback.dev",
	}, "no url here", 42); !strings.Contains(script, `"http://fallback.dev/asset/?id=42"`) {
		t.Errorf("without a serve base, the domain is used")
	}
}

func TestHostScriptFillsEveryPlaceholder(t *testing.T) {
	script := hostScriptFor(config{
		Domain: "mercs.dev",
	}, serveLoadscript, 42)

	for _, p := range hostPlaceholders {
		if strings.Contains(script, p) {
			t.Errorf("%s was left in the host script", p)
		}
	}
}

func TestHostScriptMapNoneSkipsTheMap(t *testing.T) {
	cfg := config{
		Domain: "mercs.dev",
		MapLocation: "none",
		MapOverride: true,
	}
	script := hostScriptFor(cfg, serveLoadscript, 42)

	// the script's own guard, "if _MAP_LOCATION ~= "" then", becomes this once the map is empty
	if !strings.Contains(script, `if "" ~= "" then`) {
		t.Fatalf("the map guard does not see an empty map location")
	}

	if strings.Contains(script, "asset/?id=42") {
		t.Errorf("map=none still loads the default map")
	}
}

func TestHostScriptMapOverrideIsVerbatim(t *testing.T) {
	cfg := config{
		Domain: "mercs.dev",
		MapLocation: "https://example.com/map.rbxl",
		MapOverride: true,
	}

	if script := hostScriptFor(cfg, serveLoadscript, 42); !strings.Contains(script, `"https://example.com/map.rbxl"`) {
		t.Errorf("the override map is not used verbatim")
	}
}

func TestHostScriptTakesBaseAndPresenceFromServe(t *testing.T) {
	script := hostScriptFor(config{
		Domain: "fallback.dev",
	}, serveLoadscript, 42)
	if !strings.Contains(script, `"http://www.mercs.dev/asset/?id=42"`) {
		t.Errorf("map location did not use the serve script's base")
	}

	if !strings.Contains(script, `Visit:SetPing("https://www.mercs.dev/game/serverpresence?ticket=abc123", 30)`) {
		t.Errorf("presence ping was not carried over")
	}
}

func TestHostScriptUsesTheLoopbackHostping(t *testing.T) {
	if script := hostScriptFor(config{
		Domain: "mercs.dev",
	}, serveLoadscript, 42); !strings.Contains(script, "http://127.0.0.1:64990/hostping/42") {
		t.Errorf("host script does not report to the loopback hostping route")
	}
}

func TestHostScriptCarriesTheJoinVerification(t *testing.T) {
	script := hostScriptFor(config{
		Domain: "mercs.dev",
		GameserverKey: "0123456789abcdef0123",
		JoinVerify: joinVerifyEnforce,
	}, serveLoadscript, 42)

	for _, want := range []string{`local key = "0123456789abcdef0123"`, `local jarJoinVerify = "enforce"`, `place = 42`, `url .. "/game/verify"`} {
		if !strings.Contains(script, want) {
			t.Errorf("host script is missing %s", want)
		}
	}
}
