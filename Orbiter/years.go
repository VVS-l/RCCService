package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

const (
	// maxYearsBytes caps the CoreGUI year packages model, which is a few hundred KB of Lua
	maxYearsBytes = 16 << 20

	// yearsFile is the CoreGUI year packages model in RCC's content folder, loaded by the host script as rbxasset://jaryears.rbxmx
	yearsFile = "jaryears.rbxmx"
)

// saveContentFile writes body into dir as name, through a temporary file, so a running server never reads a half-written one
func saveContentFile(dir, name string, body []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create content folder: %w", err)
	}

	temp := filepath.Join(dir, name+".tmp")
	if err := os.WriteFile(temp, body, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}

	if err := os.Rename(temp, filepath.Join(dir, name)); err != nil {
		return fmt.Errorf("save %s: %w", name, err)
	}

	return nil
}

// downloadYears fetches the CoreGUI year packages from the Site's /game/years.rbxmx and saves them into the gameserver RCC's content folder (RCC_HOST_EXE's when set).
// Like places (see downloadPlace), the 2016 RCC does not load a model from an http:// address in the host script, though it loads rbxasset:// files from its own content folder at once.
func (o *orbiter) downloadYears() error {
	exe, err := hostRCCExe(o.cfg.HostExe)
	if err != nil {
		return err
	}

	res, err := o.site.Get(o.cfg.SiteURL + "/game/years.rbxmx")
	if err != nil {
		return fmt.Errorf("fetch year packages: %w", err)
	}

	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch year packages: status %d", res.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, maxYearsBytes+1))
	if err != nil {
		return fmt.Errorf("read year packages: %w", err)
	}

	if len(body) > maxYearsBytes {
		return fmt.Errorf("year packages exceed %d MiB", maxYearsBytes>>20)
	}

	return saveContentFile(filepath.Join(filepath.Dir(exe), "content"), yearsFile, body)
}
