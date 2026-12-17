package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"

	c "github.com/TwiN/go-color"
)

// abuseReportLimit caps an in-game abuse report. RCC sends the report's text and the server's recent chat, which stays well under this
const abuseReportLimit = 256 << 10

// abuseReportURL is where a hosted place's RCC posts the abuse reports its players send from the in-game Report menu
func abuseReportURL(id int) string {
	return fmt.Sprintf("http://%s:%d/abusereport/%d", loopbackHost, loopbackPort, id)
}

// abuseReportRoute takes an abuse report from a hosted gameserver's RCC and hands it to the Site with the key, so no secret has to sit in the host script. RCC posts the report as XML: <report userID placeID gameJobID><comment/><messages><message userID/></messages></report>
func (o *orbiter) abuseReportRoute(w http.ResponseWriter, r *http.Request) {
	id, ok := gameserverID(w, r)
	if !ok {
		return
	}

	// only a gameserver this Orbiter is running can report, so a stray local request can't file reports for any place
	if server, _ := o.gameserverByID(id); server == nil {
		writeError(w, http.StatusNotFound, "gameserver not found for this ID")
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, abuseReportLimit))
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			writeError(w, http.StatusRequestEntityTooLarge, "abuse report too large")
			return
		}

		writeError(w, http.StatusBadRequest, "failed to read abuse report: "+err.Error())

		return
	}

	if len(bytes.TrimSpace(body)) == 0 {
		writeError(w, http.StatusBadRequest, "empty abuse report")
		return
	}

	if err := o.postAbuseReport(id, body); err != nil {
		Log(c.InRed(fmt.Sprintf("[abusereport] %d failed to reach the Site: %s", id, err)))
		writeError(w, http.StatusBadGateway, "failed to send the abuse report to the Site")

		return
	}

	Log(c.InGreen(fmt.Sprintf("[abusereport] %d sent an abuse report", id)))
	w.WriteHeader(http.StatusOK)
}

// postAbuseReport forwards a gameserver's abuse report to the Site's in-game report route
func (o *orbiter) postAbuseReport(id int, report []byte) error {
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/game/report/%d", o.cfg.SiteURL, id), bytes.NewReader(report))
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/xml")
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
