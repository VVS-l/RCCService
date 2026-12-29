package main

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// config is the Orbiter's whole environment, read and checked once at startup
type config struct {
	Key, // ORBITER_KEY: the bearer for every Site-facing call, in both directions
	Domain, // DOMAIN: the public domain, gs.{Domain} serves the status streams in production
	SiteURL, // SITE_URL: the Site's address for the serve, place and render callbacks
	SetupDomain string // SETUPDOMAIN: where the 2013 client files are downloaded from
	Dev bool // ENV=dev: the status streams on :64992 over plain HTTP
	MaxJobsPerRCC, RCCBasePort, HostExpiration int // seconds; 0 = jobs last practically forever and are closed explicitly
	DefaultEngine, // engine for a start without ?engine=
	MapLocation string // RCC_MAP_LOCATION, used verbatim when MapOverride is set ("none" skips the map)
	MapOverride bool
	RCCSpawn string // modeDirect or modeDetached
	HostExe string // RCC_HOST_EXE: optional RCCService.exe for host (gameserver) jobs; render jobs use the default exe
	R15Exe string // RCC_R15_EXE: a second RCCService.exe, with R15 switched on, for games that can have R15 characters. Its content folder must be the same one as HostExe's (a link to it), as places are only downloaded once. Empty makes every game R6
	TeamExe string // RCC_TEAM_EXE: an RCCService.exe with Team Create switched on, for editing places together in JAR Studio. Empty turns that off
	LoopbackHost string // RCC_LOOPBACK_HOST: host for the Orbiter's loopback callbacks in host scripts (default 127.0.0.1); set to a client-trusted name that resolves to loopback for engines that trust-check URLs
	GameserverKey string // GAMESERVER_KEY: the Site's game-server bridge key, which host scripts send with their calls to the Site's /game routes; empty turns those calls off
	JoinVerify string // JOIN_VERIFY: joinVerifyLog (default) only reports players the Site cannot verify, joinVerifyEnforce removes them and keeps them out of the bridges
}

const (
	engineStudio = "studio" // 2013 Studio hosted gameservers
	engineRCC = "rcc" // gameservers hosted as jobs on RCCService instances

	modeDirect = "direct" // the RCC instance is a child process of the Orbiter
	modeDetached = "detached" // launched like a manual start and tracked by pid (Windows)

	joinVerifyLog = "log" // report unverified players, but let them stay
	joinVerifyEnforce = "enforce" // kick unverified players, and only verified ones may use the bridges

	minKeyLength = 16
)

// reGameserverKey is what a gameserver key may hold. It is written into a Lua string in the host script, so anything that could end that string is refused
var reGameserverKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// placeholderKeys are the example values from the env files. A key equal to one is refused
var placeholderKeys = []string{"password", "change-me-to-a-long-random-key", "replace-me-with-a-long-random-key"}

// isPlaceholderKey reports whether key is one of the example values
func isPlaceholderKey(key string) bool {
	return slices.Contains(placeholderKeys, key)
}

// loadConfig reads and checks the environment. lookup is os.LookupEnv in production
func loadConfig(lookup func(string) (string, bool)) (config, error) {
	var (
		cfg config
		err error
	)

	get := func(name string) string {
		v, _ := lookup(name)

		return strings.TrimSpace(v)
	}

	// str returns a required value, recording the first problem found
	str := func(name string) string {
		v := get(name)
		if v == "" && err == nil {
			err = fmt.Errorf("%s is required", name)
		}

		return v
	}

	// intVar returns a required integer of at least minimum
	intVar := func(name string, minimum int) int {
		v := str(name)

		if err != nil {
			return 0
		}

		n, convErr := strconv.Atoi(v)
		if convErr != nil || n < minimum {
			err = fmt.Errorf("%s must be an integer of at least %d", name, minimum)

			return 0
		}

		return n
	}
	cfg.Key = get("ORBITER_KEY")

	switch {
	case len(cfg.Key) < minKeyLength:
		return cfg, fmt.Errorf("ORBITER_KEY must be at least %d characters", minKeyLength)
	case isPlaceholderKey(cfg.Key):
		return cfg, errors.New("ORBITER_KEY is an example value, set a real one")
	}

	cfg.Domain = str("DOMAIN")
	cfg.SetupDomain = str("SETUPDOMAIN")
	cfg.SiteURL = str("SITE_URL")

	if err == nil {
		switch u, parseErr := url.Parse(cfg.SiteURL); {
		case parseErr != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "":
			err = errors.New("SITE_URL must be an absolute http or https URL")
		case strings.HasSuffix(cfg.SiteURL, "/"):
			err = errors.New("SITE_URL must not end with a slash")
		}
	}

	switch env := str("ENV"); env {
	case "dev":
		cfg.Dev = true
	case "production":
	default:
		if err == nil {
			err = errors.New(`ENV must be "dev" or "production"`)
		}
	}

	cfg.MaxJobsPerRCC = intVar("MAX_JOBS_PER_RCC", 1)
	cfg.RCCBasePort = intVar("RCC_BASE_PORT", 1)
	cfg.HostExpiration = intVar("HOST_EXPIRATION", 0)
	cfg.DefaultEngine = get("DEFAULT_ENGINE")

	if cfg.DefaultEngine == "" {
		cfg.DefaultEngine = engineRCC
	}

	if cfg.DefaultEngine != engineStudio && cfg.DefaultEngine != engineRCC {
		return cfg, errors.New("DEFAULT_ENGINE must be studio or rcc")
	}

	cfg.RCCSpawn = get("RCC_SPAWN")

	switch cfg.RCCSpawn {
	case "":
		cfg.RCCSpawn = modeDirect

		if runtime.GOOS == "windows" {
			cfg.RCCSpawn = modeDetached
		}
	case modeDetached, modeDirect:
	default:
		return cfg, errors.New("RCC_SPAWN must be direct or detached")
	}

	cfg.MapLocation, cfg.MapOverride = lookup("RCC_MAP_LOCATION")

	cfg.HostExe = get("RCC_HOST_EXE")
	cfg.R15Exe = get("RCC_R15_EXE")
	cfg.TeamExe = get("RCC_TEAM_EXE")

	cfg.LoopbackHost = get("RCC_LOOPBACK_HOST")
	if cfg.LoopbackHost == "" {
		cfg.LoopbackHost = "127.0.0.1"
	}

	cfg.GameserverKey = get("GAMESERVER_KEY")

	switch {
	case cfg.GameserverKey == "":
	case len(cfg.GameserverKey) < minKeyLength || isPlaceholderKey(cfg.GameserverKey):
		return cfg, fmt.Errorf("GAMESERVER_KEY must be at least %d characters and not an example value (generate one with `openssl rand -hex 32`)", minKeyLength)
	case !reGameserverKey.MatchString(cfg.GameserverKey):
		return cfg, errors.New("GAMESERVER_KEY may only hold letters, digits, _ and -")
	}

	cfg.JoinVerify = get("JOIN_VERIFY")

	switch cfg.JoinVerify {
	case "":
		cfg.JoinVerify = joinVerifyLog
	case joinVerifyLog, joinVerifyEnforce:
	default:
		return cfg, errors.New("JOIN_VERIFY must be log or enforce")
	}

	if err != nil {
		return cfg, err
	}

	return cfg, nil
}
