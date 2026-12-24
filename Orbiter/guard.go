package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	c "github.com/TwiN/go-color"
)

const (
	// guardLogLimit caps one batch of Seal (anti-cheat) events from a gameserver. The host script sends at most 50 at a time
	guardLogLimit = 128 << 10

	// the most events the Orbiter passes on from one batch, and the longest detail it keeps
	maxGuardEvents = 200
	maxGuardDetail = 300

	// how many batches can wait for the Site before new ones are dropped, so a Site outage can't pile up memory
	guardQueueSize = 256
)

var (
	// the Site marks each serve loadscript with whether the place runs with FilteringEnabled. A place whose owner chose legacy mode says false; anything else, including an older Site that sends no marker, gets FilteringEnabled
	reFilteringEnabled = regexp.MustCompile(`(?m)^-- JAR:FilteringEnabled=(true|false)\s*$`)

	// the Site also marks whether the place can have R15 characters. Anything but true, including an older Site that sends no marker, keeps the place R6
	reR15 = regexp.MustCompile(`(?m)^-- JAR:R15=true\s*$`)

	guardKinds = regexp.MustCompile(`^[A-Za-z]{1,24}$`)
	guardActions = map[string]bool{"flag": true, "reset": true, "kick": true}
)

// filteringEnabledFor reads a serve loadscript's FilteringEnabled marker as a Lua boolean
func filteringEnabledFor(serve string) string {
	if m := reFilteringEnabled.FindStringSubmatch(serve); m != nil && m[1] == "false" {
		return "false"
	}

	return "true"
}

// r15For reports whether a game can have R15 characters: its serve loadscript's R15 marker says so, and there is an RCC to run it on
func r15For(cfg config, serve string) bool {
	return cfg.R15Exe != "" && reR15.MatchString(serve)
}

// guardEvent is one thing Seal noticed in a hosted gameserver. User is the player's number, or 0 when the server could not tell who it was
type guardEvent struct {
	User int64 `json:"user"`
	Kind string `json:"kind"`
	Detail string `json:"detail"`
	Action string `json:"action"`
	Time int64 `json:"time"`
}

// guardBatch is what a hosted gameserver sends every few seconds while Seal has something to say
type guardBatch struct {
	JobID string `json:"jobId"`
	Events []guardEvent `json:"events"`
}

// guardForward is a batch waiting to go to the Site
type guardForward struct {
	id int
	body []byte
}

// guardURL is where a hosted place's RCC posts what Seal noticed
func guardURL(id int) string {
	return fmt.Sprintf("http://%s:%d/anticheat/%d", loopbackHost, loopbackPort, id)
}

// rawGuardBatch is a batch as RCC's JSONEncode writes it, where every number may come out as a float
type rawGuardBatch struct {
	JobID string `json:"jobId"`
	Events []struct {
		User float64 `json:"user"`
		Kind string `json:"kind"`
		Detail string `json:"detail"`
		Action string `json:"action"`
		Time float64 `json:"time"`
	} `json:"events"`
}

// parseGuardBatch reads and tidies a batch from RCC, dropping events with no recognisable kind
func parseGuardBatch(body []byte) (guardBatch, error) {
	var raw rawGuardBatch
	if err := json.Unmarshal(body, &raw); err != nil {
		return guardBatch{}, err
	}

	batch := guardBatch{JobID: truncateUTF8(strings.TrimSpace(raw.JobID), maxChatJobID)}

	for _, e := range raw.Events {
		if len(batch.Events) == maxGuardEvents {
			break
		}

		if !guardKinds.MatchString(e.Kind) {
			continue
		}

		action := e.Action
		if !guardActions[action] {
			action = "flag"
		}

		event := guardEvent{Kind: e.Kind, Action: action, Time: int64(e.Time), Detail: truncateUTF8(strings.TrimSpace(strings.ToValidUTF8(e.Detail, "")), maxGuardDetail)}
		if e.User >= 1 {
			event.User = int64(e.User)
		}

		batch.Events = append(batch.Events, event)
	}

	return batch, nil
}

// guardRoute takes a batch of Seal events from a hosted gameserver's RCC and queues it for the Site, answering at once, since RCC waits on the post and its game would stall while the Site is slow
func (o *orbiter) guardRoute(w http.ResponseWriter, r *http.Request) {
	id, ok := gameserverID(w, r)
	if !ok {
		return
	}

	// only a gameserver this Orbiter is running can report, so a stray local request can't accuse anyone
	if server, _ := o.gameserverByID(id); server == nil {
		writeError(w, http.StatusNotFound, "gameserver not found for this ID")
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, guardLogLimit))
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			writeError(w, http.StatusRequestEntityTooLarge, "anti-cheat batch too large")
			return
		}

		writeError(w, http.StatusBadRequest, "failed to read anti-cheat batch: "+err.Error())

		return
	}

	batch, err := parseGuardBatch(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "anti-cheat batch is not valid JSON: "+err.Error())
		return
	}

	if len(batch.Events) == 0 {
		w.WriteHeader(http.StatusOK)
		return
	}

	for _, e := range batch.Events {
		if e.Action == "kick" {
			Log(c.InYellow(fmt.Sprintf("[seal] %d kicked player %d: %s", id, e.User, e.Detail)))
		}
	}

	out, err := json.Marshal(batch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encode anti-cheat batch")
		return
	}

	o.guardOnce.Do(func() {
		o.guardQueue = make(chan guardForward, guardQueueSize)
		go o.forwardGuard()
	})

	select {
	case o.guardQueue <- guardForward{id, out}:
	default:
		Log(c.InYellow(fmt.Sprintf("[seal] %d dropped %d events, as the Site is not keeping up", id, len(batch.Events))))
	}

	w.WriteHeader(http.StatusOK)
}

// forwardGuard sends queued Seal batches to the Site, one at a time and in order
func (o *orbiter) forwardGuard() {
	for batch := range o.guardQueue {
		if err := o.postGuard(batch.id, batch.body); err != nil {
			Log(c.InRed(fmt.Sprintf("[seal] %d failed to reach the Site: %s", batch.id, err)))
		}
	}
}

// postGuard sends a gameserver's Seal batch to the Site's anti-cheat route
func (o *orbiter) postGuard(id int, batch []byte) error {
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/game/anticheat/%d", o.cfg.SiteURL, id), bytes.NewReader(batch))
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+o.cfg.Key)

	res, err := o.site.Do(req)
	if err != nil {
		return err
	}

	defer res.Body.Close()

	io.Copy(io.Discard, res.Body)

	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the Site responded %s", res.Status)
	}

	return nil
}
