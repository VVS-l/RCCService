package main

import (
	"strings"
	"testing"
)

func TestFilteringEnabledFor(t *testing.T) {
	cases := map[string]string{
		"print 1\n-- JAR:FilteringEnabled=false\n": "false",
		"print 1\n-- JAR:FilteringEnabled=true\n": "true",
		"print 1\n": "true", // an older Site with no marker still gets FilteringEnabled
		"print '-- JAR:FilteringEnabled=false'\n": "true", // only a whole-line marker counts
	}

	for serve, want := range cases {
		if got := filteringEnabledFor(serve); got != want {
			t.Errorf("filteringEnabledFor(%q) = %s, want %s", serve, got, want)
		}
	}
}

func TestR15For(t *testing.T) {
	cases := map[string]bool{
		"print 1\n-- JAR:FilteringEnabled=true\n-- JAR:R15=true\n": true,
		"print 1\n-- JAR:R15=false\n": false,
		"print 1\n": false, // an older Site with no marker keeps its games R6
		"print '-- JAR:R15=true'\n": false, // only a whole-line marker counts
	}

	for serve, want := range cases {
		if got := r15For(config{R15Exe: "x"}, serve); got != want {
			t.Errorf("r15For(%q) = %t, want %t", serve, got, want)
		}

		if r15For(config{}, serve) {
			t.Errorf("r15For(%q) is true without an RCC for it", serve)
		}
	}
}

func TestParseGuardBatch(t *testing.T) {
	body := `{"jobId":" job ","events":[
		{"user":7.0,"kind":"speed","detail":" 60 studs/s ","action":"reset","time":1700000000.0},
		{"user":0,"kind":"bridge","detail":"fake JARList","action":"flag","time":1},
		{"user":3,"kind":"bad kind!","detail":"x","action":"flag","time":1},
		{"user":3,"kind":"fly","detail":"` + strings.Repeat("a", 400) + `","action":"explode","time":1}
	]}`

	batch, err := parseGuardBatch([]byte(body))
	if err != nil {
		t.Fatal(err)
	}

	if batch.JobID != "job" {
		t.Errorf("job id = %q", batch.JobID)
	}

	if len(batch.Events) != 3 {
		t.Fatalf("got %d events, want 3", len(batch.Events))
	}

	if e := batch.Events[0]; e.User != 7 || e.Kind != "speed" || e.Detail != "60 studs/s" || e.Action != "reset" || e.Time != 1700000000 {
		t.Errorf("first event = %+v", e)
	}

	if e := batch.Events[1]; e.User != 0 || e.Kind != "bridge" {
		t.Errorf("second event = %+v", e)
	}

	if e := batch.Events[2]; e.Action != "flag" || len(e.Detail) != maxGuardDetail {
		t.Errorf("third event action %q, detail length %d", e.Action, len(e.Detail))
	}
}
