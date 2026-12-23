package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// as RCC's JSONEncode writes it: numbers as floats, a whisper with a recipient, and lines that should be dropped
const testChatBatch = `{"jobId":"job-1","messages":[{"user":7,"text":"hello","time":1.7e9},{"user":7,"to":9,"text":" psst ","time":1700000001},{"user":0,"text":"nobody","time":1},{"user":9,"text":"   ","time":1}]}`

func TestParseChatBatch(t *testing.T) {
	batch, err := parseChatBatch([]byte(testChatBatch))
	if err != nil {
		t.Fatal(err)
	}

	want := chatBatch{
		JobID: "job-1",
		Messages: []chatMessage{
			{User: 7, Text: "hello", Time: 1700000000},
			{User: 7, To: 9, Text: "psst", Time: 1700000001},
		},
	}

	got, _ := json.Marshal(batch)
	wanted, _ := json.Marshal(want)

	if string(got) != string(wanted) {
		t.Errorf("batch = %s, want %s", got, wanted)
	}

	if _, err := parseChatBatch([]byte("not json")); err == nil {
		t.Errorf("parseChatBatch accepted junk")
	}
}

func TestTruncateUTF8KeepsWholeCharacters(t *testing.T) {
	if got := truncateUTF8("héllo", 2); got != "h" {
		t.Errorf("truncateUTF8 = %q, want %q", got, "h")
	}

	if got := truncateUTF8("hi", 5); got != "hi" {
		t.Errorf("truncateUTF8 = %q, want %q", got, "hi")
	}
}

func TestChatLogIsForwardedWithTheKey(t *testing.T) {
	type request struct{ auth, path, body string }

	got := make(chan request, 1)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- request{r.Header.Get("Authorization"), r.URL.Path, string(body)}
	}))

	defer site.Close()

	o := testOrbiter(t)
	o.cfg.SiteURL = site.URL
	o.registerServer(12, newGameserver(12, engineRCC, &udpRelay{}))

	if rec := serveBody(o.loopbackMux(), http.MethodPost, "/chatlog/12", "", testChatBatch); rec.Code != http.StatusOK {
		t.Fatalf("chatlog = %d, want 200", rec.Code)
	}

	select {
	case req := <-got:
		if req.auth != "Bearer "+testKey {
			t.Errorf("Authorization = %q, want the Orbiter key", req.auth)
		}

		if req.path != "/api/game/chat/12" {
			t.Errorf("path = %q, want /api/game/chat/12", req.path)
		}

		if !strings.Contains(req.body, `"text":"psst"`) || strings.Contains(req.body, "nobody") {
			t.Errorf("body = %s, want the tidied batch", req.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the chat batch never reached the Site")
	}
}

func TestChatLogNeedsARunningGameserver(t *testing.T) {
	o := testOrbiter(t)

	if rec := serveBody(o.loopbackMux(), http.MethodPost, "/chatlog/12", "", testChatBatch); rec.Code != http.StatusNotFound {
		t.Fatalf("chatlog for an unknown server = %d, want 404", rec.Code)
	}
}

func TestChatLogRejectsBadAndOversizedBodies(t *testing.T) {
	o := testOrbiter(t)
	o.registerServer(12, newGameserver(12, engineRCC, &udpRelay{}))

	if rec := serveBody(o.loopbackMux(), http.MethodPost, "/chatlog/12", "", "{"); rec.Code != http.StatusBadRequest {
		t.Errorf("junk chatlog = %d, want 400", rec.Code)
	}

	if rec := serveBody(o.loopbackMux(), http.MethodPost, "/chatlog/12", "", strings.Repeat("x", chatLogLimit+1)); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized chatlog = %d, want 413", rec.Code)
	}
}

func TestHostScriptSendsChatToTheOrbiter(t *testing.T) {
	script := hostScriptFor(config{Domain: "mercs.dev"}, serveLoadscript, 42)

	if !strings.Contains(script, `game:HttpPost("http://127.0.0.1:64990/chatlog/42"`) {
		t.Errorf("host script does not send chat to the loopback route")
	}
}

// RCC's JSONEncode fails on anything but ASCII, so chat has to be written without it, or an emoji hides the message and loses the batch
func TestHostScriptSendsChatWithoutJSONEncode(t *testing.T) {
	script := hostScriptFor(config{Domain: "mercs.dev"}, serveLoadscript, 42)

	for _, bad := range []string{`JSONEncode({ text = message`, `messages = batch })`} {
		if strings.Contains(script, bad) {
			t.Errorf("host script passes chat text to JSONEncode: %s", bad)
		}
	}
	if !strings.Contains(script, `jsonText(message)`) {
		t.Errorf("host script does not write chat text with jsonText")
	}
}
