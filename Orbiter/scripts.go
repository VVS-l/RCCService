package main

const (
	// Lua that runs inside the RCC and Studio processes. The placeholders are filled in by the Orbiter

	// hostEpilogue is prepended to every host script sent to RCC. IMPORTANT: OpenJobEx script environments on this RCC build don't pump a scheduler - wait() and delay() never resume - so all reporting here is synchronous at script start, or fires off of engine events once RunService:Run() pumps the heartbeat in the rest of the script
	hostEpilogue = `print "[Orbiter][RCC]: Reporting to the Orbiter..."
local Players = game:GetService "Players"

pcall(function()
	game:HttpPost("_PING_URL", "Loaded", true, "text/json")
end)

Players.PlayerAdded:connect(function(player)
	pcall(function()
		game:HttpPost("_PING_URL", "PlayerAdded\n" .. tostring(player.userId), true, "text/json")
		print(("[Orbiter][RCC]: Player %d added and reported"):format(player.userId))
	end)
end)

Players.PlayerRemoving:connect(function(player)
	pcall(function()
		game:HttpPost("_PING_URL", "PlayersLeft\n" .. tostring(player.userId), true, "text/json")
		print(("[Orbiter][RCC]: Player %d left and reported"):format(player.userId))
	end)
end)`

	// rccHostScript is the RCC-safe host script. IMPORTANT: OpenJobEx script environments don't pump a scheduler on this RCC build - wait() and delay() never resume - so this is entirely inline (see gameserver.txt) and ends with RunService:Run(), which takes over the script forever while pumping everything else (including the reporting code the epilogue prepends)
	rccHostScript = `print "[Orbiter][RCC]: Starting hosted gameserver..."

local ScriptContext = game:GetService("ScriptContext")
local NetworkServer = game:GetService("NetworkServer")
local Players = game:GetService("Players")
local Visit = game:GetService("Visit")
local RunService = game:GetService("RunService")
local ContentProvider = game:GetService("ContentProvider")
local InsertService = game:GetService("InsertService")

pcall(function() settings().Network.UseInstancePacketCache = true end)
pcall(function() settings().Network.UsePhysicsPacketCache = true end)
settings()["Task Scheduler"].PriorityMethod = Enum.PriorityMethod.AccumulatedError
settings().Network.PhysicsSend = Enum.PhysicsSendMethod.TopNErrors
settings().Network.ExperimentalPhysicsEnabled = true
pcall(function() settings().Diagnostics:LegacyScriptMode() end)
pcall(function() settings().Diagnostics.LuaRamLimit = 0 end)

ScriptContext.ScriptsDisabled = true

local url = "http://_BASE_URL"

pcall(function() game:SetPlaceID(_PLACE_ID, false) end)
pcall(function() game:GetService("ChangeHistoryService"):SetEnabled(false) end)

pcall(function() Players:SetAbuseReportUrl("_ABUSE_REPORT_URL") end)
-- the engine's own chat filter, which filters each message before it is passed on to other players, so even a modded client never receives the raw text
pcall(function() Players:SetChatFilterUrl(url .. "/moderation/filtertext") end)
pcall(function() ScriptInformationProvider = game:GetService("ScriptInformationProvider"); ScriptInformationProvider:SetAssetUrl(url .. "/asset/") end)
pcall(function() ContentProvider:SetBaseUrl(url .. "/") end)
pcall(function() game:GetService("BadgeService"):SetPlaceId(_PLACE_ID) end)
pcall(function() game:GetService("BadgeService"):SetIsBadgeLegalUrl("") end)
pcall(function() InsertService:SetBaseSetsUrl(url .. "/Game/Tools/InsertAsset.ashx?nsets=10&type=base") end)
pcall(function() InsertService:SetUserSetsUrl(url .. "/Game/Tools/InsertAsset.ashx?nsets=20&type=user&userid=%d") end)
pcall(function() InsertService:SetCollectionUrl(url .. "/Game/Tools/InsertAsset.ashx?sid=%d") end)
pcall(function() InsertService:SetAssetUrl(url .. "/asset?id=%d") end)
pcall(function() InsertService:SetAssetVersionUrl(url .. "/asset?assetversionid=%d") end)

if _MAP_LOCATION ~= "" then
	print "[Orbiter][RCC]: loading map..."
	game:Load(_MAP_LOCATION)
	print "[Orbiter][RCC]: map loaded"
end

Players.PlayerAdded:connect(function(player)
	print("Player " .. player.userId .. " added")
end)
Players.PlayerRemoving:connect(function(player)
	print("Player " .. player.userId .. " leaving")
end)

-- JAR player list bridge: the server half of the custom player list. Two RemoteFunctions in ReplicatedStorage answer the JARPlayerList LocalScript from the Site's /game/social routes. The acting player always comes from the invoking Player, never from what the client sends, and the shared key stays in this server-only job. wait() never resumes here, so everything runs inside the invoke callbacks.
pcall(function()
	local key = "_GAMESERVER_KEY"
	if key == "" then
		print "[JAR] player list bridge off: no gameserver key is set"
		return
	end
	local HttpService = game:GetService("HttpService")
	local BridgePlayers = game:GetService("Players")
	local headshotBase = url .. "/Thumbs/Avatar.ashx?x=100&y=100&userId="

	local function post(path, body)
		local ok, res = pcall(function()
			return game:HttpPost(url .. path, HttpService:JSONEncode(body), true, "application/json")
		end)
		if not ok then
			print("[JAR] bridge " .. path .. " failed: " .. tostring(res))
			return nil
		end
		local dok, data = pcall(function() return HttpService:JSONDecode(res) end)
		if dok and type(data) == "table" then return data end
		print("[JAR] bridge " .. path .. " returned no JSON")
		return nil
	end

	-- a small per-player throttle, so one client cannot hammer the Site
	local lastCall = {}
	local function allowed(player, kind, gap)
		local k = kind .. tostring(player.userId)
		local now = tick()
		if lastCall[k] and now - lastCall[k] < gap then return false end
		lastCall[k] = now
		return true
	end

	local cached = {}
	local validActions = { friend = true, accept = true, unfriend = true, cancel = true, decline = true, block = true, unblock = true }

	local listRemote = Instance.new("RemoteFunction")
	listRemote.Name = "JARList"
	listRemote.OnServerInvoke = function(player)
		if cached[player] and not allowed(player, "l", 1) then return cached[player] end
		local players = BridgePlayers:GetPlayers()
		local others = {}
		for i, p in ipairs(players) do others[i] = p.userId end
		local data = post("/game/social/relations", { key = key, viewer = player.userId, others = others })
		local info = (data and type(data.players) == "table") and data.players or {}
		local entries = {}
		for _, p in ipairs(players) do
			local e = info[tostring(p.userId)] or {}
			local icons = {}
			if type(e.icons) == "table" then
				for _, icon in ipairs(e.icons) do
					-- the 2016 client only loads images from a fixed list of paths ("Request failed", never sent, for anything else), so icons use thumbs/asset.ashx, which Caddy maps back to /api/name-icon
					local image = tostring(icon.image or "")
					local iconId, version = image:match("/api/name%-icon/([%w_%-]+)%.png%?v=(%w+)")
					if iconId then
						image = "http://www.roblox.com/Thumbs/Asset.ashx?jaricon=" .. iconId .. "&v=" .. version
					end
					icons[#icons + 1] = { image = image, name = tostring(icon.name or "") }
				end
			end
			entries[#entries + 1] = {
				userId = p.userId,
				name = p.Name,
				headshot = headshotBase .. tostring(p.userId),
				icons = icons,
				friend = e.friend == true,
				incoming = e.incoming == true,
				outgoing = e.outgoing == true,
				blocked = e.blocked == true,
				isLocal = p == player,
				showNametag = e.showNametag,
				chatRole = type(e.chatRole) == "string" and e.chatRole or "none",
				-- the viewer's own settings (such as the client theme), passed through unchanged
				prefs = (p == player) and (e.prefs or (data and data.prefs)) or nil,
				friendsOnline = (p == player) and (e.friendsOnline or (data and data.friendsOnline)) or nil,
			}
		end
		cached[player] = entries
		return entries
	end

	local actionRemote = Instance.new("RemoteFunction")
	actionRemote.Name = "JARAction"
	actionRemote.OnServerInvoke = function(player, action, target, value)
		-- setpref saves one of the player's own settings to their account; the player is always the invoking one
		if action == "setpref" then
			local pref = target
			if type(pref) ~= "string" or #pref == 0 or #pref > 64 then return nil end
			if type(value) ~= "boolean" and (type(value) ~= "string" or #value > 200) then return nil end
			if not allowed(player, "p", 0.25) then return nil end
			cached[player] = nil
			local data = post("/game/social/pref", { key = key, actor = player.userId, pref = pref, value = value })
			if not data or data.ok == false then return nil end
			return { ok = true }
		end
		if type(action) ~= "string" or not validActions[action] then return nil end
		target = tonumber(target)
		if not target or target == player.userId then return nil end
		if not allowed(player, "a", 0.5) then return nil end
		cached[player] = nil
		local data = post("/game/social/action", { key = key, actor = player.userId, target = target, action = action })
		local s = data and data.state
		if type(s) ~= "table" then return nil end
		print(("[JAR] bridge action %s by %d on %d"):format(action, player.userId, target))
		return { friend = s.friend == true, incoming = s.incoming == true, outgoing = s.outgoing == true, blocked = s.blocked == true }
	end

	BridgePlayers.PlayerRemoving:connect(function(player)
		cached[player] = nil
		lastCall["l" .. tostring(player.userId)] = nil
		lastCall["a" .. tostring(player.userId)] = nil
		lastCall["p" .. tostring(player.userId)] = nil
	end)

	local rs = game:GetService("ReplicatedStorage")
	listRemote.Parent = rs
	actionRemote.Parent = rs

	-- the client half: the JARPlayerList LocalScript, loaded from RCC's content folder into StarterPlayerScripts
	local sp = game:GetService("StarterPlayer")
	local sps = sp:FindFirstChild("StarterPlayerScripts")
	if not sps then sps = Instance.new("StarterPlayerScripts"); sps.Parent = sp end
	local ok, objs = pcall(function() return game:GetObjects("rbxasset://jarplayerlist.rbxmx") end)
	if ok and objs[1] then
		objs[1].Parent = sps
		print "[JAR] player list bridge ready, JARPlayerList in StarterPlayerScripts"
	else
		print("[JAR] player list bridge ready, but JARPlayerList failed to load: " .. tostring(objs))
	end
end)

NetworkServer:Start(_SERVER_PORT)
print "[Orbiter][RCC]: network server started"
_PRESENCE_PING

-- report to the Orbiter right away; anything below this line runs forever once RunService:Run() takes over, and nothing past the end of the script ever executes
pcall(function() game:HttpPost("_HOSTPING_URL", "Ready", true, "text/json") end)

-- periodic engine liveness reports, once every ~600 heartbeats into an integer
local heartbeat_count = 0
RunService.Heartbeat:connect(function()
	heartbeat_count = heartbeat_count + 1
	if heartbeat_count % 600 == 0 then
		pcall(function() game:HttpPost("_HOSTPING_URL", "Heartbeat", true, "text/json") end)
	end
end)

-- inactivity report (like Studio's host.lua: 5 minutes after the last player leaves, including the initial grace period before anyone joins). game:Shutdown() doesn't exist in RCC jobs, so the Orbiter closes the job on receiving this
local lastActive = os.time()
local hasReportedUnused = false
local RCCPlayers = game:GetService("Players")

RCCPlayers.PlayerAdded:connect(function()
	lastActive = os.time()
end)

RCCPlayers.PlayerRemoving:connect(function()
	lastActive = os.time()
end)

RunService.Heartbeat:connect(function()
	if not hasReportedUnused and #RCCPlayers:GetPlayers() == 0 and os.time() - lastActive > 300 then
		hasReportedUnused = true
		print "[Orbiter][RCC]: server empty for 5 minutes, requesting shutdown"
		pcall(function() game:HttpPost("_HOSTPING_URL", "Unoccupied", true, "text/json") end)
	end
end)

-- chat log: what players say is kept and sent to the Orbiter in batches every few seconds, since each post holds up the game until it returns
local HttpService = game:GetService("HttpService")
local chatJobId = ""
pcall(function() chatJobId = game.JobId end)
local chatBuffer = {}
local lastChatFlush = os.time()

local function flushChat()
	if #chatBuffer == 0 then return end
	local batch = chatBuffer
	chatBuffer = {}
	lastChatFlush = os.time()
	local encoded, body = pcall(function() return HttpService:JSONEncode({ jobId = chatJobId, messages = batch }) end)
	if not encoded then
		print("[Orbiter][RCC]: failed to encode chat: " .. tostring(body))
		return
	end
	pcall(function() game:HttpPost("_CHATLOG_URL", body, true, "text/json") end)
end

local function logChatOf(player)
	player.Chatted:connect(function(message, recipient)
		local line = { user = player.userId, text = message, time = os.time() }
		if recipient then line.to = recipient.userId end
		chatBuffer[#chatBuffer + 1] = line
		if #chatBuffer >= 100 then flushChat() end
	end)
end

Players.PlayerAdded:connect(logChatOf)
for _, player in ipairs(Players:GetPlayers()) do logChatOf(player) end

-- a leaving player's last words go out straight away, in case they were the last one and the server closes
Players.PlayerRemoving:connect(function() flushChat() end)

RunService.Heartbeat:connect(function()
	if #chatBuffer > 0 and os.time() - lastChatFlush >= 5 then flushChat() end
end)

-- chat filter: the engine passes each message on to the other players unfiltered, so the host also asks the Site to filter it (blocking, as game:HttpPost is the only call that works here) and sends the filtered text to the clients through JARFilteredChat, which the chat and bubble chat show instead of the raw message. If the Site cannot be reached, the message is hidden rather than shown unfiltered
local filteredChat = Instance.new("RemoteEvent")
filteredChat.Name = "JARFilteredChat"
local chatEventParent = nil
pcall(function() chatEventParent = game:GetService("RobloxReplicatedStorage") end)
if not chatEventParent then chatEventParent = game:GetService("ReplicatedStorage") end
filteredChat.Parent = chatEventParent

local function hideAll(message)
	return (string.gsub(message, "%S", "#"))
end

local function filterChat(player, message)
	local ok, filtered = pcall(function()
		local body = HttpService:JSONEncode({ text = message, userId = player.userId })
		local response = HttpService:JSONDecode(game:HttpPost(url .. "/moderation/filtertext", body, true, "application/json"))
		return response.data.white
	end)
	if ok and type(filtered) == "string" then return filtered end
	print("[Orbiter][RCC]: chat filter failed: " .. tostring(filtered))
	return hideAll(message)
end

local function fireChat(fire)
	local ok, err = pcall(fire)
	if not ok then print("[Orbiter][RCC]: sending filtered chat failed: " .. tostring(err)) end
end

-- chatType is "All", "Team", or "Whisper"
local function passOnChat(chatType, player, message, target)
	if type(message) ~= "string" or message == "" then return end
	local filtered = filterChat(player, message)
	if chatType == "Whisper" and target then
		fireChat(function() filteredChat:FireClient(player, player, filtered, chatType, target) end)
		if target ~= player then fireChat(function() filteredChat:FireClient(target, player, filtered, chatType, target) end) end
	elseif chatType == "Team" then
		for _, other in ipairs(Players:GetPlayers()) do
			if not other.Neutral and other.TeamColor == player.TeamColor then
				fireChat(function() filteredChat:FireClient(other, player, filtered, chatType) end)
			end
		end
	else
		fireChat(function() filteredChat:FireAllClients(player, filtered, "All") end)
	end
end

-- each player's Chatted fires on the server (the chat log relies on it), while Players.PlayerChatted seems not to (chat never reached clients when it was relied on). Chatted only tells whispers apart, so team chat goes to everyone for now
local function filterChatOf(player)
	player.Chatted:connect(function(message, recipient)
		passOnChat(recipient and "Whisper" or "All", player, message, recipient)
	end)
end
Players.PlayerAdded:connect(filterChatOf)
for _, player in ipairs(Players:GetPlayers()) do filterChatOf(player) end

ScriptContext:SetTimeout(10)
ScriptContext.ScriptsDisabled = false

game:GetService("RunService"):Run()`
)
