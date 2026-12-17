package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testAbuseReport = `<report userID="7" placeID="12" gameJobID="job"><comment>AbuserID:9;Swearing;bad words</comment><messages /></report>`

func TestAbuseReportIsForwardedWithTheKey(t *testing.T) {
	var gotAuth, gotPath, gotType, gotBody string

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		gotType = r.Header.Get("Content-Type")
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
	}))

	defer site.Close()

	o := testOrbiter(t)
	o.cfg.SiteURL = site.URL
	o.registerServer(12, newGameserver(12, engineRCC, &udpRelay{}))

	if rec := serveBody(o.loopbackMux(), http.MethodPost, "/abusereport/12", "", testAbuseReport); rec.Code != http.StatusOK {
		t.Fatalf("abusereport = %d, want 200", rec.Code)
	}

	if gotAuth != "Bearer "+testKey {
		t.Errorf("Authorization = %q, want the Orbiter key", gotAuth)
	}

	if gotPath != "/api/game/report/12" {
		t.Errorf("path = %q, want /api/game/report/12", gotPath)
	}

	if gotType != "application/xml" {
		t.Errorf("Content-Type = %q, want application/xml", gotType)
	}

	if gotBody != testAbuseReport {
		t.Errorf("body = %q, want the report unchanged", gotBody)
	}
}

func TestAbuseReportNeedsARunningGameserver(t *testing.T) {
	o := testOrbiter(t)

	if rec := serveBody(o.loopbackMux(), http.MethodPost, "/abusereport/12", "", testAbuseReport); rec.Code != http.StatusNotFound {
		t.Fatalf("abusereport for an unknown server = %d, want 404", rec.Code)
	}
}

func TestAbuseReportRejectsEmptyAndOversizedBodies(t *testing.T) {
	o := testOrbiter(t)
	o.registerServer(12, newGameserver(12, engineRCC, &udpRelay{}))

	if rec := serveBody(o.loopbackMux(), http.MethodPost, "/abusereport/12", "", "  "); rec.Code != http.StatusBadRequest {
		t.Errorf("empty abusereport = %d, want 400", rec.Code)
	}

	if rec := serveBody(o.loopbackMux(), http.MethodPost, "/abusereport/12", "", strings.Repeat("x", abuseReportLimit+1)); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized abusereport = %d, want 413", rec.Code)
	}
}

func TestAbuseReportFailsWhenTheSiteRefuses(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusForbidden)
	}))

	defer site.Close()

	o := testOrbiter(t)
	o.cfg.SiteURL = site.URL
	o.registerServer(12, newGameserver(12, engineRCC, &udpRelay{}))

	if rec := serveBody(o.loopbackMux(), http.MethodPost, "/abusereport/12", "", testAbuseReport); rec.Code != http.StatusBadGateway {
		t.Fatalf("abusereport the Site refused = %d, want 502", rec.Code)
	}
}

func TestHostScriptSendsAbuseReportsToTheOrbiter(t *testing.T) {
	script := hostScriptFor(config{Domain: "mercs.dev"}, serveLoadscript, 42)

	if !strings.Contains(script, `Players:SetAbuseReportUrl("http://127.0.0.1:64990/abusereport/42")`) {
		t.Errorf("host script does not send abuse reports to the loopback route")
	}

	if strings.Contains(script, "_ABUSE_REPORT_URL") {
		t.Errorf("host script left the abuse report placeholder unfilled")
	}
}
