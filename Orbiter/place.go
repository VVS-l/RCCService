package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
)

const (
	// maxPlaceBytes matches the Site's upload limit for place files
	maxPlaceBytes = 100 << 20

	// placesFolder is where downloaded places are kept, inside RCC's content folder, so a host script can load one as rbxasset://places-hosted/<id>.rbxl
	placesFolder = "places-hosted"
)

// placeContentDir is the folder in the gameserver RCC's content folder that holds downloaded places
func placeContentDir(hostExe string) (string, error) {
	exe, err := hostRCCExe(hostExe)
	if err != nil {
		return "", err
	}

	return filepath.Join(filepath.Dir(exe), "content", placesFolder), nil
}

// downloadPlace fetches a place file from the Site's /game/{id} route, which gives it out with the key, and saves it into RCC's content folder. It returns the rbxasset:// address to load it from.
// The 2016 RCC refuses to game:Load a place from an http:// address (it fails with a curl "bad URL" error before sending anything), though it loads rbxasset:// files from its own content folder.
func (o *orbiter) downloadPlace(id int) (string, error) {
	return o.savePlace(fmt.Sprintf("/game/%d", id), o.cfg.HostExe, strconv.Itoa(id))
}

// savePlace fetches a place file from a path on the Site and saves it under a name in the content folder of an RCC
func (o *orbiter) savePlace(path, exe, name string) (string, error) {
	dir, err := placeContentDir(exe)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequest(http.MethodGet, o.cfg.SiteURL+path, nil)
	if err != nil {
		return "", fmt.Errorf("build place request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+o.cfg.Key)

	res, err := o.site.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch place: %w", err)
	}

	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch place: status %d", res.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, maxPlaceBytes+1))
	if err != nil {
		return "", fmt.Errorf("read place: %w", err)
	}

	if len(body) > maxPlaceBytes {
		return "", fmt.Errorf("place exceeds %d MiB", maxPlaceBytes>>20)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create places folder: %w", err)
	}

	name += ".rbxl"

	// written to a temporary file first, so a running server never sees a half-written place
	temp := filepath.Join(dir, name+".tmp")
	if err := os.WriteFile(temp, body, 0o644); err != nil {
		return "", fmt.Errorf("write place: %w", err)
	}

	if err := os.Rename(temp, filepath.Join(dir, name)); err != nil {
		return "", fmt.Errorf("save place: %w", err)
	}

	return "rbxasset://" + placesFolder + "/" + name, nil
}
