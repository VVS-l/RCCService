package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	c "github.com/TwiN/go-color"
)

const (
	// chatLogLimit caps one batch of chat from a gameserver. The host script sends what was said in the last few seconds, which stays well under this
	chatLogLimit = 256 << 10

	// the most messages the Orbiter passes on from one batch, and the longest message it keeps. The 2016 chat box stops at 200 characters
	maxChatMessages = 500
	maxChatText = 1000
	maxChatJobID = 100

	// how many batches can wait for the Site before new ones are dropped, so a Site outage can't pile up memory
	chatQueueSize = 256
)

// chatMessage is one line a player said in a hosted gameserver. User and To are players' numbers, which the game client identifies them by. To is set only for a whisper. Time is when the gameserver saw it, in Unix seconds
type chatMessage struct {
	User int64 `json:"user"`
	To int64 `json:"to,omitempty"`
	Text string `json:"text"`
	Time int64 `json:"time"`
}

// chatBatch is what a hosted gameserver sends every few seconds while players talk
type chatBatch struct {
	JobID string `json:"jobId"`
	Messages []chatMessage `json:"messages"`
}

// chatForward is a batch waiting to go to the Site
type chatForward struct {
	id int
	body []byte
}

// chatLogURL is where a hosted place's RCC posts what its players say
func chatLogURL(id int) string {
	return fmt.Sprintf("http://%s:%d/chatlog/%d", loopbackHost, loopbackPort, id)
}

// rawChatBatch is a batch as RCC's JSONEncode writes it, where every number may come out as a float
type rawChatBatch struct {
	JobID string `json:"jobId"`
	Messages []struct {
		User float64 `json:"user"`
		To float64 `json:"to"`
		Text string `json:"text"`
		Time float64 `json:"time"`
	} `json:"messages"`
}

// parseChatBatch reads and tidies a batch from RCC, dropping lines with no speaker or no text
func parseChatBatch(body []byte) (chatBatch, error) {
	var raw rawChatBatch
	if err := json.Unmarshal(body, &raw); err != nil {
		return chatBatch{}, err
	}

	batch := chatBatch{JobID: truncateUTF8(strings.TrimSpace(raw.JobID), maxChatJobID)}

	for _, m := range raw.Messages {
		if len(batch.Messages) == maxChatMessages {
			break
		}

		text := strings.TrimSpace(strings.ToValidUTF8(m.Text, ""))
		if m.User < 1 || text == "" {
			continue
		}

		msg := chatMessage{User: int64(m.User), Text: truncateUTF8(text, maxChatText), Time: int64(m.Time)}
		if m.To >= 1 {
			msg.To = int64(m.To)
		}

		batch.Messages = append(batch.Messages, msg)
	}

	return batch, nil
}

// truncateUTF8 cuts s to at most n bytes without splitting a character
func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}

	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}

	return s[:n]
}

// chatLogRoute takes a batch of chat from a hosted gameserver's RCC and queues it for the Site, answering at once, since RCC waits on the post and its game would stall while the Site is slow
func (o *orbiter) chatLogRoute(w http.ResponseWriter, r *http.Request) {
	id, ok := gameserverID(w, r)
	if !ok {
		return
	}

	// only a gameserver this Orbiter is running can log chat, so a stray local request can't put words in anyone's mouth
	if server, _ := o.gameserverByID(id); server == nil {
		writeError(w, http.StatusNotFound, "gameserver not found for this ID")
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, chatLogLimit))
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			writeError(w, http.StatusRequestEntityTooLarge, "chat batch too large")
			return
		}

		writeError(w, http.StatusBadRequest, "failed to read chat batch: "+err.Error())

		return
	}

	batch, err := parseChatBatch(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "chat batch is not valid JSON: "+err.Error())
		return
	}

	if len(batch.Messages) == 0 {
		w.WriteHeader(http.StatusOK)
		return
	}

	out, err := json.Marshal(batch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encode chat batch")
		return
	}

	o.chatOnce.Do(func() {
		o.chatQueue = make(chan chatForward, chatQueueSize)
		go o.forwardChat()
	})

	select {
	case o.chatQueue <- chatForward{id, out}:
	default:
		Log(c.InYellow(fmt.Sprintf("[chatlog] %d dropped %d messages, as the Site is not keeping up", id, len(batch.Messages))))
	}

	w.WriteHeader(http.StatusOK)
}

// forwardChat sends queued chat batches to the Site, one at a time and in order
func (o *orbiter) forwardChat() {
	for batch := range o.chatQueue {
		if err := o.postChatLog(batch.id, batch.body); err != nil {
			Log(c.InRed(fmt.Sprintf("[chatlog] %d failed to reach the Site: %s", batch.id, err)))
		}
	}
}

// postChatLog sends a gameserver's chat batch to the Site's chat log route
func (o *orbiter) postChatLog(id int, batch []byte) error {
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/game/chat/%d", o.cfg.SiteURL, id), bytes.NewReader(batch))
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
