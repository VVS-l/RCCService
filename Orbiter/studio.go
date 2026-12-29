package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// teamFrom is what a Team Create server's id is more than its place's. JAR Studio's servers are gameservers like any other, with an id of their own, so a place can have one beside its game. The Site has the same number (Site/src/lib/server/studio/servers.ts). It isn't a multiple of proxyOffset, which keeps the server's port apart from that of the game
const teamFrom = 5_000_012_500

// teamPlaceOf finds the place that a Team Create server edits; ok = the id is of such a server
func teamPlaceOf(id int) (place int, ok bool) {
	return id - teamFrom, id > teamFrom && id < testFrom
}

// testFrom is the same for a play test: a game's own host script, though with the version of the game that is open in someone's JAR Studio. The engine still gets the place's real id, which it can't tell from more than 32 bits, while the Site is told the server's, and so knows not to count anything of it
const testFrom = 8_000_006_250

// testPlaceOf finds the place that a play test is of; ok = the id is of such a server
func testPlaceOf(id int) (place int, ok bool) {
	return id - testFrom, id > testFrom
}

// teamHostScript opens a place for several people to edit in JAR Studio. The engine does the editing itself, once it is told to be a "cloud edit" server. The place's own scripts never run here, nor does its physics.
// wait() and delay() never resume in this job, so all of it runs from Heartbeat and engine events
const teamHostScript = `print "[Orbiter][RCC]: Starting Team Create server..."

local Players = game:GetService("Players")
local RunService = game:GetService("RunService")
local HttpService = game:GetService("HttpService")
local NetworkServer = game:GetService("NetworkServer")

local url = "http://_BASE_URL"
local key = "_GAMESERVER_KEY"
local place = _PLACE_ID
local server = _SERVER_ID

local function tell(status)
	pcall(function() game:HttpPost("_HOSTPING_URL", status, true, "text/json") end)
end
local function ask(path, body)
	body.key = key
	body.place = server
	local ok, answer = pcall(function()
		return HttpService:JSONDecode(game:HttpPost(url .. path, HttpService:JSONEncode(body), true, "application/json"))
	end)
	if ok and type(answer) == "table" then return answer end
	print("[JAR] the Site did not answer " .. path .. ": " .. tostring(answer))
end

pcall(function() settings().Diagnostics:LegacyScriptMode() end)
pcall(function() game:SetPlaceID(place, false) end)
pcall(function() game:SetUniverseId(place) end)
pcall(function() game:GetService("ContentProvider"):SetBaseUrl(url .. "/") end)
pcall(function() game:GetService("InsertService"):SetAssetUrl(url .. "/asset?id=%d") end)
pcall(function() game:GetService("ScriptInformationProvider"):SetAssetUrl(url .. "/asset/") end)

game:Load(_MAP_LOCATION)
NetworkServer:ConfigureAsCloudEditServer()

-- Every Studio that joins leaves its camera behind, so there is only ever one to start with
pcall(function()
	local kept = false
	for _, camera in ipairs(workspace:GetChildren()) do
		if camera.ClassName == "Camera" and camera.Name == "Camera" and #camera:GetChildren() == 0 then
			if kept then camera:Destroy() end
			kept = true
		end
	end
end)

-- The Site gives the secret that this place is saved with. The engine saves by itself when someone publishes in their Studio, without a word to scripts, so the address for that is the one it is always left with
local ticket
local function savesTo(publish)
	game:SetServerSaveUrl(url .. "/game/studio/save?place=" .. place .. "&ticket=" .. ticket .. (publish and "&publish=1" or ""))
end
local function save()
	if not ticket then return false end
	local ok, problem = pcall(function()
		savesTo(false)
		game:ServerSave()
	end)
	if not ok then print("[JAR] could not save: " .. tostring(problem)) end
	pcall(savesTo, true)
	return ok
end

-- A Studio says itself who it is, so whoever joins is checked with the Site, which gave them a secret to bring along. Whoever is not let in is out before anything they do counts
local verified = {}
local queue = {}
local function check(player)
	local appearance = ""
	pcall(function() appearance = player.CharacterAppearance end)
	local answer = ask("/game/verify", { player = player.userId, name = player.Name, appearance = appearance })
	if answer and answer.ok == true then
		verified[player] = true
		print("[JAR] " .. player.Name .. " (" .. player.userId .. ") is editing")
	else
		print("[JAR] refused " .. player.Name .. " (" .. player.userId .. ")")
		pcall(function() player:Kick("JAR could not check your account. Open the game again from the Start Page.") end)
	end
end

local changed = false -- whether anyone was in since the last save
local lastSave, lastAsk, lastPing, lastActive = os.time(), 0, 0, os.time()
local closing = false

Players.PlayerAdded:connect(function(player) queue[#queue + 1] = player end)
Players.PlayerRemoving:connect(function(player)
	if verified[player] then
		verified[player] = nil
		changed = true
		lastSave = 0 -- as soon as it can
	end
	lastActive = os.time()
end)

-- Whoever turned Team Create off leaves by themselves, as their Studio opens the game again in the usual way. It hangs if it is also told to leave
local offSince
local function turnOff(by)
	print "[JAR] Team Create is off, closing"
	offSince = os.time()
	if changed then save() end
	for _, player in ipairs(Players:GetPlayers()) do
		if player.userId ~= by then
			pcall(function() player:Kick("Team Create was turned off for this game. Your work is saved.") end)
		end
	end
end

RunService.Heartbeat:connect(function()
	if closing then return end
	local now = os.time()
	if offSince then
		if #Players:GetPlayers() == 0 or now - offSince >= 30 then
			closing = true
			tell("Closed")
		end
		return
	end
	local player = table.remove(queue, 1)
	if player and player.Parent then check(player) end

	if now - lastPing >= 15 then
		lastPing = now
		tell("Heartbeat")
	end
	local ids = {}
	for each in pairs(verified) do
		if each.Parent then ids[#ids + 1] = each.userId end
	end
	if #ids > 0 then
		changed = true
		lastActive = now
	end
	if now - lastAsk >= 5 and (#ids > 0 or not ticket) then
		lastAsk = now
		local answer = ask("/game/studio/team", { players = ids })
		if answer then
			if not ticket and answer.save then
				ticket = answer.save
				pcall(savesTo, true)
			end
			if answer.on == false then return turnOff(answer.by) end
			local out = {}
			for _, id in ipairs(answer.out or {}) do out[id] = true end
			for each in pairs(verified) do
				if out[each.userId] then
					pcall(function() each:Kick("You can no longer edit this game.") end)
				end
			end
		end
	end
	if changed and now - lastSave >= 120 then
		lastSave = now
		if save() and #ids == 0 then changed = false end
	end
	if #Players:GetPlayers() == 0 and now - lastActive > 120 then
		closing = true
		if changed then save() end
		print "[JAR] nobody is editing, closing"
		tell("Unoccupied")
	end
end)

NetworkServer:Start(_SERVER_PORT)
print "[Orbiter][RCC]: Team Create server started"
tell("Ready")`

// composeTeamScript builds the host script of a Team Create server
func (o *orbiter) composeTeamScript(id, place int) (string, error) {
	if o.cfg.TeamExe == "" {
		return "", errors.New("RCC_TEAM_EXE is not set, so there is no Team Create")
	}

	serve, err := o.fetchServeScript(place)
	if err != nil {
		return "", err
	}

	baseURL := o.cfg.Domain

	if m := reBaseURL.FindStringSubmatch(string(serve)); m != nil {
		baseURL = m[1]
	}

	local, err := o.savePlace(fmt.Sprintf("/studio/teamcreate/%d/file", place), o.cfg.TeamExe, strconv.Itoa(id))
	if err != nil {
		return "", err
	}

	return strings.NewReplacer("_BASE_URL", baseURL, "_GAMESERVER_KEY", o.cfg.GameserverKey, "_PLACE_ID", strconv.Itoa(place), "_SERVER_ID", strconv.Itoa(id), "_SERVER_PORT", strconv.Itoa(idToPort(id)), "_HOSTPING_URL", hostpingURL(id), "_MAP_LOCATION", strconv.Quote(local)).Replace(teamHostScript), nil
}
