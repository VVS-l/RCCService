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
-- a game that can have R15 characters asks the Site whether each player is R6 or R15. The engine takes the address for that from the first secure base URL it is given, and only trusts the assetgame host; everything else keeps using the one set after it
if _R15 then pcall(function() ContentProvider:SetBaseUrl("https://assetgame.roblox.com/") end) end
pcall(function() ContentProvider:SetBaseUrl(url .. "/") end)
pcall(function() game:GetService("BadgeService"):SetPlaceId(_PLACE_ID) end)
pcall(function() game:GetService("BadgeService"):SetIsBadgeLegalUrl("") end)
-- game badges: the Site's /game/badge routes award them to players it verified in this game, and answer whether a player has one and whether one can be awarded. The engine fills in each "%d", so the shared key goes in the URL only when it needs no escaping (a "%" in it would break the template)
do
	local badgeKey = "_GAMESERVER_KEY"
	if badgeKey ~= "" and badgeKey:match("^[%w%-_%.~]+$") then
		local BadgeService = game:GetService("BadgeService")
		local q = "?key=" .. badgeKey
		-- a play test's badges are only shown, never given
		if _SERVER_ID ~= _PLACE_ID then q = q .. "&server=_SERVER_ID" end
		pcall(function() BadgeService:SetAwardBadgeUrl(url .. "/game/badge/award" .. q .. "&UserID=%d&BadgeID=%d&PlaceID=%d") end)
		pcall(function() BadgeService:SetHasBadgeUrl(url .. "/game/badge/has" .. q .. "&UserID=%d&BadgeID=%d&place=" .. _PLACE_ID) end)
		pcall(function() BadgeService:SetIsBadgeDisabledUrl(url .. "/game/badge/disabled" .. q .. "&BadgeID=%d&PlaceID=%d") end)
	else
		print "[JAR] game badges off: no gameserver key is set, or it has characters a URL would need escaped"
	end
end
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

-- Seal: FilteringEnabled is on unless the place's owner chose legacy mode on the Site (the serve loadscript carries the choice). It is set after the map loads, since the place file carries its own value. Game scripts also lose loadstring and HttpService, the two ways a free-model backdoor fetches and runs code from outside
local sealFilteringEnabled = _FILTERING_ENABLED
pcall(function() workspace.FilteringEnabled = sealFilteringEnabled end)
pcall(function() game:GetService("ServerScriptService").LoadStringEnabled = false end)
pcall(function() game:GetService("HttpService").HttpEnabled = false end)
print("[Seal]: FilteringEnabled " .. tostring(workspace.FilteringEnabled))

Players.PlayerAdded:connect(function(player)
	print("Player " .. player.userId .. " added")
end)
Players.PlayerRemoving:connect(function(player)
	print("Player " .. player.userId .. " leaving")
end)

-- JAR join verification. The 2016 client picks its own userId and Name, so a modified client could join as anyone, staff included, and act as them wherever the game trusts player.userId (the player list and admin bridges, chat logs, reports). The Site's join script puts a single-use join proof in the player's CharacterAppearance URL, and the Site's /game/verify checks it against the userId, Name and this place. jarVerify(player) asks the Site once and remembers the answer, so it gives the same answer whichever code asks first: the admin panel and bridges call it themselves rather than relying on the order PlayerAdded handlers run in. Joining players are also checked from Heartbeat, outside the join handshake. In "enforce" mode (set by the Orbiter's join verify setting) a player the Site refuses is removed, and jarVerifiedOk(player) is false for them; in "log" mode refusals are only printed. Declared before the bridges, so their functions can see it
local jarVerified = {}
local jarJoinVerify = "_JOIN_VERIFY"
local jarVerifyKey = "_GAMESERVER_KEY"
local jarVerifying = {}
local jarVerifyQueue = {}
local VerifyHttp = game:GetService("HttpService")

-- An account can only be in a game once, and the newest join stays. Left alone, this engine takes the older player out of Players when the same account joins again but leaves their connection open, so that client keeps running without a character, and the game server can crash later. The older one is told why and disconnected instead. This works from the connections, as GetPlayers has neither of the two while the engine swaps them. Kick is no use here: its message no longer reaches a player being taken out, and it disconnects everyone with the player's id, the newer join included
local jarClosing = {}
local jarNotify

local function jarPlayerOf(connection)
	local ok, player = pcall(function() return connection:GetPlayer() end)
	return ok and player or nil
end

-- whether the player's account is also here through another join
local function jarElsewhere(player)
	for _, connection in ipairs(NetworkServer:GetChildren()) do
		local other = jarPlayerOf(connection)
		if other and other ~= player and other.userId == player.userId then return true end
	end
	return false
end

local function jarCloseOlder(player)
	for _, connection in ipairs(NetworkServer:GetChildren()) do
		if jarPlayerOf(connection) == player then
			print("[JAR] " .. tostring(player.Name) .. " (" .. tostring(player.userId) .. ") joined again, so the older join is closed")
			if jarNotify then jarNotify(player, "notice", "You joined this game again from another window or device, so this one was closed.") end
			-- a second is enough for the message to arrive
			jarClosing[#jarClosing + 1] = { connection = connection, at = tick() + 1 }
		end
	end
end
RunService.Heartbeat:connect(function()
	local first = jarClosing[1]
	if not first or tick() < first.at then return end
	table.remove(jarClosing, 1)
	pcall(function() first.connection:CloseConnection() end)
end)

-- true once the Site has verified the player; false if it refused them, the Site could not be reached (asked again next time), or no key is set
local function jarVerify(player)
	if jarVerified[player] ~= nil then return jarVerified[player] end
	if jarVerifyKey == "" or jarVerifying[player] then return false end
	jarVerifying[player] = true
	local appearance = ""
	pcall(function() appearance = player.CharacterAppearance end)
	local ok, data = pcall(function()
		local body = VerifyHttp:JSONEncode({ key = jarVerifyKey, player = player.userId, name = player.Name, place = _SERVER_ID, appearance = appearance })
		return VerifyHttp:JSONDecode(game:HttpPost(url .. "/game/verify", body, true, "application/json"))
	end)
	jarVerifying[player] = nil
	if ok and type(data) == "table" and data.ok == true then
		jarVerified[player] = true
		print("[JAR] verified " .. tostring(player.Name) .. " (" .. tostring(player.userId) .. ")")
		return true
	end
	if not ok or type(data) ~= "table" then
		print("[JAR] could not reach the Site to verify " .. tostring(player.Name) .. ": " .. tostring(data))
		return false
	end
	jarVerified[player] = false
	print("[JAR] the Site refused " .. tostring(player.Name) .. " (" .. tostring(player.userId) .. ") at join verification")
	if jarJoinVerify == "enforce" then
		pcall(function() player:Kick("JAR could not verify your account. Please join again from the website.") end)
	end
	return false
end

local function jarVerifiedOk(player)
	if jarJoinVerify ~= "enforce" then return true end
	return jarVerify(player)
end

if jarVerifyKey == "" then print "[JAR] join verification off: no gameserver key is set" end
Players.PlayerAdded:connect(function(player)
	jarVerifyQueue[#jarVerifyQueue + 1] = player
end)
for _, player in ipairs(Players:GetPlayers()) do jarVerifyQueue[#jarVerifyQueue + 1] = player end
-- one player per heartbeat, so a slow Site holds up a single frame at a time
RunService.Heartbeat:connect(function()
	local player = table.remove(jarVerifyQueue, 1)
	if player and player.Parent then pcall(jarVerify, player) end
end)
Players.PlayerRemoving:connect(function(player)
	local elsewhere = jarElsewhere(player)
	if elsewhere then jarCloseOlder(player) end
	-- tell the Site the player left, so their profile stops saying In Game straight away rather than when their client's last check-in goes stale. Only players the Site verified at join are reported, so a modified client cannot clear someone else's presence. Done here, before the verification is forgotten. A player whose account is still here through a newer join has not left
	if jarVerified[player] == true and not elsewhere then
		local ok, res = pcall(function()
			return game:HttpPost(url .. "/game/left", VerifyHttp:JSONEncode({ key = jarVerifyKey, place = _SERVER_ID, player = player.userId }), true, "application/json")
		end)
		if not ok then print("[JAR] leave report failed: " .. tostring(res)) end
	end
	-- until an older join is closed its client can still ask for things, which the Site would refuse
	if elsewhere then jarVerified[player] = false else jarVerified[player] = nil end
	jarVerifying[player] = nil
end)

-- JAR playtime rewards: once a minute the host tells the Site which players in this server the Site verified at join, and the Site pays Jux for every 15 minutes of play, up to a daily most. Players whose join was not verified are never sent, and the Site checks each one again against a verified join to this place, so a modified client cannot earn as anyone else. Runs from Heartbeat, as wait() never resumes here
local jarPlaytimeAt = os.time()
RunService.Heartbeat:connect(function()
	if jarVerifyKey == "" or os.time() - jarPlaytimeAt < 60 then return end
	jarPlaytimeAt = os.time()
	local ids = {}
	for _, player in ipairs(Players:GetPlayers()) do
		if jarVerified[player] == true then ids[#ids + 1] = player.userId end
	end
	if #ids == 0 then return end
	local ok, res = pcall(function()
		return game:HttpPost(url .. "/game/playtime", VerifyHttp:JSONEncode({ key = jarVerifyKey, place = _SERVER_ID, players = ids }), true, "application/json")
	end)
	if not ok then print("[JAR] playtime report failed: " .. tostring(res)) end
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
		if not jarVerifiedOk(player) then return nil end
		if cached[player] and not allowed(player, "l", 1) then return cached[player] end
		local players = BridgePlayers:GetPlayers()
		local others = {}
		for i, p in ipairs(players) do others[i] = p.userId end
		local data = post("/game/social/relations", { key = key, viewer = player.userId, others = others, place = _PLACE_ID })
		-- when the Site cannot answer (a deploy restarting it), keep the last list rather than one with no icons, so the client keeps showing them
		if not data or type(data.players) ~= "table" then return cached[player] end
		local info = data.players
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
				-- what this game's owner lets JAR draw over the game (nametags, role icons, the player list, friend toasts, chat extras), from the game's In-game settings on the Site
				game = (p == player) and type(e.game) == "table" and e.game or nil,
			}
		end
		cached[player] = entries
		return entries
	end

	local actionRemote = Instance.new("RemoteFunction")
	actionRemote.Name = "JARAction"
	actionRemote.OnServerInvoke = function(player, action, target, value)
		if not jarVerifiedOk(player) then return nil end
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

-- JAR developer products: things a game sells again and again and gives out itself. Game passes are sold the same way, except that the player keeps them, so there is no receipt. The engine's own way asks Roblox's servers, which do not answer for JAR, so the buy window (PurchasePromptScript2 in the client) asks here instead, and the Site does the selling (its /game/product routes).
-- A purchase only starts from the engine's ClientPurchaseSuccess event, which a game's own scripts cannot send, so no game can buy something for a player who did not press Buy. It carries the token of an offer that was made to that very player, with the price they were shown.
-- The game hears about it through JARModern, which stands in for MarketplaceService.ProcessReceipt: a BindableEvent hands it the receipt and another brings back its answer. What it has not given out yet stays with the Site and is offered again when the player joins or buys something else.
pcall(function()
	local key = "_GAMESERVER_KEY"
	if key == "" then return end
	local HttpService = game:GetService("HttpService")
	local Marketplace = game:GetService("MarketplaceService")
	local ServerStorage = game:GetService("ServerStorage")
	local ReplicatedStorage = game:GetService("ReplicatedStorage")
	local intMax = 2147483647

	local function post(path, body)
		body.key = key
		body.place = _SERVER_ID
		local ok, res = pcall(function()
			return game:HttpPost(url .. "/game/product/" .. path, HttpService:JSONEncode(body), true, "application/json")
		end)
		if not ok then
			print("[JAR] product " .. path .. " failed: " .. tostring(res))
			return nil
		end
		local dok, data = pcall(function() return HttpService:JSONDecode(res) end)
		return dok and type(data) == "table" and data or nil
	end

	local calls = {}
	local function allowed(player, kind, gap)
		local k = kind .. tostring(player.userId)
		local now = tick()
		if calls[k] and now - calls[k] < gap then return false end
		calls[k] = now
		return true
	end

	-- the engine only sells ids up to 2^31 - 1, and newer Roblox products have higher ones. JARModern sells those by a lower number and tells everyone here which id it stands for
	local bigIds = Instance.new("Folder")
	bigIds.Name = "JARProductIds"
	-- the higher id each player was last asked to buy, by user id. Kept for each player, so that a modified client can only mix up its own
	local bigAsked = {}
	local function noteBigId(userId, id, info)
		if id <= intMax then return end
		if userId then bigAsked[userId] = id end
		local name = tostring(id % (intMax + 1))
		if not info or info.ok ~= true or bigIds:FindFirstChild(name) then return end
		local value = Instance.new("NumberValue")
		value.Name = name
		value.Value = id
		value.Parent = bigIds
	end
	local function fullId(player, id)
		local big = bigAsked[player.userId]
		if big and big % (intMax + 1) == id then return big end
		local value = bigIds:FindFirstChild(tostring(id))
		return value and value.Value or id
	end
	local function validId(id)
		return type(id) == "number" and id >= 1 and id <= 9007199254740991 and id % 1 == 0
	end

	-- what a product is, kept for a short while, as games ask for all of theirs at once and often
	local infos = { product = {}, pass = {} }
	local infoCount = 0
	local function infoOf(id, quiet, kind)
		if not validId(id) then return nil end
		kind = kind or "product"
		local known = infos[kind][id]
		if known and tick() - known.at < 30 then return known.info end
		if not known then
			if infoCount >= 500 then
				infos = { product = {}, pass = {} }
				infoCount = 0
			end
			infoCount = infoCount + 1
		end
		-- quiet leaves an id that has no product out of what the game's owner is told it tried to sell
		local data = post("info", { product = id, quiet = quiet, pass = kind == "pass" })
		if not data then return known and known.info or nil end
		infos[kind][id] = { at = tick(), info = data }
		return data
	end

	-- receipts
	local folder = Instance.new("Folder")
	folder.Name = "JARProducts"
	local receiptEvent = Instance.new("BindableEvent")
	receiptEvent.Name = "Receipt"
	receiptEvent.Parent = folder
	local answerEvent = Instance.new("BindableEvent")
	answerEvent.Name = "Answer"
	answerEvent.Parent = folder
	-- tells the game's scripts that a player now has a pass
	local passEvent = Instance.new("BindableEvent")
	passEvent.Name = "PassSold"
	passEvent.Parent = folder
	local infoFunction = Instance.new("BindableFunction")
	infoFunction.Name = "Info"
	infoFunction.OnInvoke = function(id, userId, isPass)
		if isPass then return infoOf(id, true, "pass") end
		local info = infoOf(id)
		if validId(id) then noteBigId(userId, id, info) end
		return info
	end
	infoFunction.Parent = folder

	-- whether the game has a ProcessReceipt. Without one there is nobody to wait for, so a purchase is done once it is paid
	local listening = false
	-- receipts the game is working on, and the ones it gave out, by purchase id. A purchase in either is never handed to it again
	local working = {}
	local given = {}
	-- purchases the Site still has to hear were given out
	local unreported = {}
	local function report(id)
		if post("done", { id = id }) then unreported[id] = nil else unreported[id] = tick() end
	end
	local function handOut(player, sale)
		if working[sale.id] or given[sale.id] then return end
		working[sale.id] = true
		receiptEvent:Fire({
			PlayerId = player.userId,
			PlaceIdWherePurchased = _PLACE_ID,
			PurchaseId = sale.id,
			ProductId = sale.product,
			CurrencySpent = sale.price,
		})
	end
	local function handOutWaiting(player)
		if not listening or jarVerified[player] ~= true then return end
		local data = post("waiting", { player = player.userId })
		if not data or type(data.sales) ~= "table" then return end
		for _, sale in ipairs(data.sales) do handOut(player, sale) end
	end
	answerEvent.Event:connect(function(id, granted)
		if id == "ready" then
			if listening then return end
			listening = true
			for _, player in ipairs(Players:GetPlayers()) do handOutWaiting(player) end
			return
		end
		if type(id) ~= "string" or not working[id] then return end
		working[id] = nil
		if granted ~= true then return end
		given[id] = true
		report(id)
	end)

	-- players who joined and are still to be asked about, as their join is only verified a moment later
	local joined = {}
	local function watchJoin(player) joined[player] = tick() end
	Players.PlayerAdded:connect(watchJoin)
	for _, player in ipairs(Players:GetPlayers()) do watchJoin(player) end
	local checkedAt = 0
	RunService.Heartbeat:connect(function()
		local now = tick()
		if now - checkedAt < 2 then return end
		checkedAt = now
		for player, since in pairs(joined) do
			if not player.Parent or now - since > 120 then
				joined[player] = nil
			elseif listening and jarVerified[player] == true then
				joined[player] = nil
				handOutWaiting(player)
			end
		end
		for id, tried in pairs(unreported) do
			if now - tried >= 10 then report(id) end
		end
	end)

	-- offers: what a player was shown in the buy window, by the token their Buy sends back
	local offers = {}
	Players.PlayerRemoving:connect(function(player)
		offers[player] = nil
		joined[player] = nil
		bigAsked[player.userId] = nil
		for _, kind in ipairs({ "o", "i" }) do calls[kind .. tostring(player.userId)] = nil end
	end)

	Marketplace.ClientPurchaseSuccess:connect(function(token, userId)
		for player, offer in pairs(offers) do
			if offer.token == token and player.userId == userId and not offer.result then
				if not jarVerifiedOk(player) then return end
				offer.result = { ok = false, reason = "the shop is not answering" }
				local sale = { id = token, player = userId, product = offer.product, price = offer.price }
				local function buy() return post("buy", { id = token, player = userId, product = offer.product, price = offer.price, pass = offer.pass }) end
				local data = buy()
				-- asking again with the same id never charges twice, and answers how the first one went
				if not data then data = buy() end
				if not data then return end
				offer.result = { ok = data.ok == true, reason = type(data.reason) == "string" and data.reason or nil }
				if data.ok ~= true then return end
				print(("[JAR] player %d bought %s %.0f for %d"):format(userId, offer.pass and "pass" or "product", offer.product, offer.price))
				if offer.pass then
					passEvent:Fire(userId, offer.product)
					return
				end
				if listening then
					handOut(player, sale)
					handOutWaiting(player)
				else
					given[token] = true
					report(token)
				end
				return
			end
		end
	end)

	local remote = Instance.new("RemoteFunction")
	remote.Name = "JARBuy"
	remote.OnServerInvoke = function(player, action, id)
		if not jarVerifiedOk(player) then return nil end
		if action == "result" then
			local offer = offers[player]
			return offer and offer.token == id and offer.result or nil
		end
		if not validId(id) then return nil end
		if action == "info" or action == "passInfo" then
			-- a game's own scripts asking about a product or a pass
			local kind = action == "info" and "product" or "pass"
			if not infos[kind][id] and not allowed(player, "i", 0.05) then return nil end
			local info = infoOf(id, true, kind)
			if kind == "product" then noteBigId(player.userId, id, info) end
			return info
		end
		local isPass = action == "pass"
		if (action ~= "offer" and not isPass) or not allowed(player, "o", 0.3) then return nil end
		local product = isPass and id or fullId(player, id)
		local data = post("info", { product = product, player = player.userId, pass = isPass })
		if not data then return nil end
		if data.owned == true then return { ok = true, owned = true, id = data.id, name = tostring(data.name), price = 0, balance = 0 } end
		if data.ok ~= true or data.forSale ~= true or type(data.price) ~= "number" then return { ok = false } end
		local token = HttpService:GenerateGUID(false)
		offers[player] = { token = token, product = product, price = data.price, pass = isPass }
		return { ok = true, token = token, id = data.id, name = tostring(data.name), price = data.price, balance = data.balance }
	end

	bigIds.Parent = ReplicatedStorage
	remote.Parent = ReplicatedStorage
	folder.Parent = ServerStorage
	print "[JAR] developer products ready"
end)

-- Seal, JAR's anti-cheat (server half). The server has the final say: it watches every character's movement, the remotes players fire, chat and tools, and moves back, kicks, or flags whoever breaks the rules. Everything it notices goes to the Orbiter in batches, which passes it on to the Site's anti-cheat log. Staff are never reset or kicked. wait() never resumes in this job, so all of it runs from Heartbeat and engine events
-- staff levels and staff-granted movement, filled in by the in-game admin panel: jarStaff[userId] = { level = n }, jarAdminExempt[userId] = os.time() deadline (math.huge for "until removed")
local jarStaff = {}
local jarAdminExempt = {}
local SealHttp = game:GetService("HttpService")
local sealJobId = ""
pcall(function() sealJobId = game.JobId end)

local function sealIsStaff(player)
	local s = jarStaff[player.userId]
	return s ~= nil and type(s.level) == "number" and s.level >= 12
end

local function sealExempt(player)
	return sealIsStaff(player) or (jarAdminExempt[player.userId] or 0) > os.time()
end

-- the event log, flushed every few seconds like the chat log, since each post holds up the game until it returns
local guardBuffer = {}
local lastGuardFlush = os.time()
local guardSentThisMinute = 0
local guardMinute = 0

local function flushGuard()
	if #guardBuffer == 0 then return end
	local batch = guardBuffer
	guardBuffer = {}
	lastGuardFlush = os.time()
	local ok, body = pcall(function() return SealHttp:JSONEncode({ jobId = sealJobId, events = batch }) end)
	if not ok then
		print("[Seal]: failed to encode events: " .. tostring(body))
		return
	end
	pcall(function() game:HttpPost("_GUARD_URL", body, true, "text/json") end)
end

-- the same thing about the same player is logged at most once every 10 seconds, and the whole server sends at most 120 events a minute, so a flood cannot become a flood of posts
local lastLogged = {}
local function guardFlag(player, kind, detail, action)
	local userId = player and player.userId or 0
	action = action or "flag"
	local key = tostring(userId) .. kind .. action
	local now = os.time()
	if action == "flag" and lastLogged[key] and now - lastLogged[key] < 10 then return end
	lastLogged[key] = now
	if guardMinute ~= math.floor(now / 60) then
		guardMinute = math.floor(now / 60)
		guardSentThisMinute = 0
	end
	if guardSentThisMinute >= 120 and action ~= "kick" then return end
	guardSentThisMinute = guardSentThisMinute + 1
	print(("[Seal]: %s %s %d: %s"):format(action, kind, userId, tostring(detail)))
	guardBuffer[#guardBuffer + 1] = { user = userId, kind = kind, detail = tostring(detail or ""):sub(1, 300), action = action, time = os.time() }
	if #guardBuffer >= 50 or action == "kick" then flushGuard() end
end

-- removes a player and logs why. Staff are only logged
local function guardKick(player, reason)
	if not player or not player.Parent then return end
	if sealExempt(player) then
		guardFlag(player, "staff", "would have been kicked: " .. tostring(reason))
		return
	end
	guardFlag(player, "kick", tostring(reason), "kick")
	pcall(function() player:Kick("Seal: you were removed from this server. (" .. tostring(reason) .. ")") end)
end

-- a sliding budget per player and bucket: true while the player has made at most max calls in the last window seconds
local buckets = {}
local function guardRateLimit(player, bucket, max, window)
	local k = bucket .. tostring(player.userId)
	local now = tick()
	local b = buckets[k]
	if not b or now - b.start >= window then
		b = { start = now, count = 0 }
		buckets[k] = b
	end
	b.count = b.count + 1
	return b.count <= max
end

-- strikes: offences add up and fade over time, so a stutter is forgiven and a pattern is not
local strikes = {}
local function strike(player, kind, amount)
	local k = kind .. tostring(player.userId)
	local now = tick()
	local s = strikes[k]
	if not s then s = { value = 0, at = now }; strikes[k] = s end
	-- one strike fades every 10 seconds
	s.value = math.max(0, s.value - (now - s.at) / 10) + amount
	s.at = now
	return s.value
end

-- movement. Every quarter second the server compares where each character is with where it was. Too fast for its WalkSpeed for 3 seconds, or in the air with nothing holding it up for 4, and the character is put back where it last stood legitimately. Repeat it and the player is kicked
local SAMPLE = 0.25
-- a gap longer than this between two samples means the server itself stalled (a slow Site call, a script timeout). The character moved on in the meantime, so that stretch is not judged and the next sample starts afresh, rather than a single long gap counting as seconds in the air or a burst of speed
local STALL = 1
local moveState = {}
local downRay = Vector3.new(0, -9, 0)
-- the ground check looks down from the centre of the character and from four points around it, so a player standing with one foot on a ledge, a railing, or the edge of a roof is still standing on something
local footOffsets = {
	Vector3.new(0, 0, 0), Vector3.new(1.4, 0, 0), Vector3.new(-1.4, 0, 0), Vector3.new(0, 0, 1.4), Vector3.new(0, 0, -1.4),
}

local function groundUnder(character, pos)
	for _, offset in ipairs(footOffsets) do
		local hit = workspace:FindPartOnRay(Ray.new(pos + offset, downRay), character)
		if hit then return hit end
	end
	return nil
end

local function rootOf(character)
	return character and (character:FindFirstChild("HumanoidRootPart") or character:FindFirstChild("Torso"))
end

local function humanoidOf(character)
	if not character then return nil end
	for _, child in ipairs(character:GetChildren()) do
		if child:IsA("Humanoid") then return child end
	end
	return nil
end

-- something the game itself put in the character to move it (a jetpack, a rocket, a vehicle), which only the server can add while FilteringEnabled is on
local function hasServerMover(character)
	for _, d in ipairs(character:GetChildren()) do
		if d:IsA("BasePart") then
			for _, m in ipairs(d:GetChildren()) do
				if m:IsA("BodyVelocity") or m:IsA("BodyPosition") or m:IsA("BodyForce") or m:IsA("BodyThrust") or m:IsA("RocketPropulsion") then return true end
			end
		end
	end
	return false
end

local function putBack(player, root, state, kind, detail)
	pcall(function()
		root.Velocity = Vector3.new(0, 0, 0)
		root.CFrame = CFrame.new(state.lastGood)
	end)
	state.pos = state.lastGood
	state.resets = state.resets + 1
	guardFlag(player, kind, detail, "reset")
	-- 5 put-backs inside a minute is no accident
	if strike(player, "reset", 1) >= 5 then guardKick(player, "moving in ways the game does not allow (" .. kind .. ")") end
end

local function checkMovement(player, now)
	local state = moveState[player]
	local character = player.Character
	local root = rootOf(character)
	local humanoid = humanoidOf(character)
	if not root or not humanoid or humanoid.Health <= 0 then moveState[player] = nil; return end
	if not state or state.root ~= root then
		moveState[player] = { root = root, pos = root.Position, lastGood = root.Position, at = now, speedStrikes = 0, airTime = 0, resets = 0 }
		return
	end
	local dt = now - state.at
	if dt < SAMPLE then return end
	local pos = root.Position
	state.at = now
	if dt > STALL then
		state.pos, state.airTime = pos, 0
		return
	end
	local seated = humanoid.Sit or humanoid.PlatformStand or root.Anchored
	if sealExempt(player) or seated or hasServerMover(character) then
		state.pos, state.lastGood, state.speedStrikes, state.airTime = pos, pos, 0, 0
		return
	end

	-- horizontal speed against what the server says this character may walk at, with room for lag and slopes
	local flat = Vector3.new(pos.X - state.pos.X, 0, pos.Z - state.pos.Z).magnitude
	local speed = flat / dt
	local allowed = math.max(humanoid.WalkSpeed, 16) * 2 + 10
	if flat > 150 and flat / dt > allowed * 4 then
		-- one big jump. Game scripts teleport players too, so this alone is only noted
		guardFlag(player, "teleport", ("moved %d studs in %.2fs"):format(flat, dt))
	end
	if speed > allowed then
		state.speedStrikes = state.speedStrikes + 1
	else
		state.speedStrikes = math.max(0, state.speedStrikes - 1)
	end
	if state.speedStrikes >= 12 then
		state.speedStrikes = 0
		putBack(player, root, state, "speed", ("%d studs/s for 3s (WalkSpeed %d, limit %d)"):format(speed, humanoid.WalkSpeed, allowed))
		return
	end

	-- flying: nothing under the character and not falling
	local ground = groundUnder(character, pos)
	local falling = (pos.Y - state.pos.Y) / dt < -2
	local climbing = false
	pcall(function() climbing = humanoid:GetState() == Enum.HumanoidStateType.Climbing end)
	if not climbing then
		-- a ladder or truss right in front of the character
		local ahead = workspace:FindPartOnRay(Ray.new(pos, root.CFrame.lookVector * 3), character)
		climbing = ahead ~= nil
	end
	if ground or falling or climbing then
		state.airTime = 0
	else
		state.airTime = state.airTime + dt
	end
	if state.airTime >= 4 then
		state.airTime = 0
		putBack(player, root, state, "fly", ("in the air for 4s at height %d"):format(pos.Y))
		return
	end

	-- noclip: the straight line from the last spot to this one goes through a solid wall
	local delta = pos - state.pos
	if delta.magnitude > 1 and delta.magnitude < 40 then
		local hit = workspace:FindPartOnRay(Ray.new(state.pos, delta), character)
		if hit and hit.CanCollide and hit.Transparency < 1 and not hit:IsDescendantOf(character) and not humanoidOf(hit.Parent) then
			if strike(player, "noclip", 1) >= 4 then
				putBack(player, root, state, "noclip", "walked through " .. hit:GetFullName())
				return
			end
		end
	end

	state.pos = pos
	if ground and state.speedStrikes == 0 then state.lastGood = pos end

	-- with FilteringEnabled off a client's own WalkSpeed or JumpPower replicates, so very high values are worth a look
	if not sealFilteringEnabled and (humanoid.WalkSpeed > 100 or humanoid.JumpPower > 200) then
		guardFlag(player, "speed", ("WalkSpeed %d, JumpPower %d (legacy mode)"):format(humanoid.WalkSpeed, humanoid.JumpPower))
	end
end

RunService.Heartbeat:connect(function()
	local now = tick()
	for _, player in ipairs(Players:GetPlayers()) do
		local ok, err = pcall(checkMovement, player, now)
		if not ok then print("[Seal]: movement check failed: " .. tostring(err)) end
	end
	if #guardBuffer > 0 and os.time() - lastGuardFlush >= 5 then flushGuard() end
end)

-- remotes. Every RemoteEvent the game makes gets a counting listener, so a client that floods any of them is flagged and then kicked. (RemoteFunctions take only one handler, so the JAR ones count calls themselves through guardRateLimit)
local watchedRemotes = setmetatable({}, { __mode = "k" })
local function watchRemote(obj)
	if watchedRemotes[obj] or not obj:IsA("RemoteEvent") then return end
	watchedRemotes[obj] = true
	obj.OnServerEvent:connect(function(player, ...)
		if guardRateLimit(player, "remote", 60, 1) then return end
		local count = buckets["remote" .. tostring(player.userId)].count
		if count == 61 then guardFlag(player, "remote", "more than 60 remote events a second, latest " .. obj:GetFullName()) end
		if count > 300 then guardKick(player, "flooding the server with remote events") end
	end)
end
-- GetDescendants is too new for this engine
local function eachDescendant(obj, fn)
	for _, child in ipairs(obj:GetChildren()) do
		fn(child)
		eachDescendant(child, fn)
	end
end
for _, container in ipairs({ workspace, game:GetService("ReplicatedStorage"), game:GetService("Lighting") }) do
	eachDescendant(container, function(d) pcall(watchRemote, d) end)
	container.DescendantAdded:connect(function(d) pcall(watchRemote, d) end)
end

-- JAR's own remotes. Whatever exists by these names now is the real one. A copy added later is a client trying to stand in for it (possible with FilteringEnabled off) and is removed, and a renamed one gets its name back
-- CoreGui windows the stock 2016 client makes that older JAR clients do not list as known: the VR panels (Modules/VR/Panel3D) are SurfaceGuis named after the panel, and some are made even outside VR
local sealStockGuis = {
	Backpack = true, Dialog = true, Healthbar = true, Keyboard = true, NotificationDetails = true,
	Notifications = true, RecenterCountdown = true, SettingsMenu = true, Topbar3D = true, UserGui = true,
}
local sealProtected = { JARList = true, JARAction = true, JARFilteredChat = true, JARPrivateChat = true, JARAdmin = true, JARBuy = true, JARProductIds = true }
local sealGenuine = setmetatable({}, { __mode = "k" })
local function protectIn(container)
	if not container then return end
	for _, child in ipairs(container:GetChildren()) do
		if sealProtected[child.Name] then
			sealGenuine[child] = child.Name
			child.Changed:connect(function(prop)
				if prop == "Name" and child.Name ~= sealGenuine[child] then
					guardFlag(nil, "bridge", child:GetFullName() .. " was renamed")
					pcall(function() child.Name = sealGenuine[child] end)
				end
			end)
		end
	end
	container.ChildAdded:connect(function(child)
		if sealProtected[child.Name] and not sealGenuine[child] then
			guardFlag(nil, "bridge", "a fake " .. child.Name .. " " .. child.ClassName .. " appeared and was removed")
			pcall(function() child:Destroy() end)
		end
	end)
	container.ChildRemoved:connect(function(child)
		if sealGenuine[child] then guardFlag(nil, "bridge", child.Name .. " was removed from " .. container.Name) end
	end)
end
-- the admin panel's remote is made further down, so the RobloxReplicatedStorage one is protected once the server starts running
local sealProtectStarted = false
local function sealProtectRemotes()
	if sealProtectStarted then return end
	sealProtectStarted = true
	protectIn(game:GetService("ReplicatedStorage"))
	local robloxStorage = nil
	pcall(function() robloxStorage = game:GetService("RobloxReplicatedStorage") end)
	protectIn(robloxStorage)
end

-- tools: a pile of new tools in a few seconds is a client handing itself items. Equipping moves a tool between the backpack and the character, so each tool counts once
local seenTools = setmetatable({}, { __mode = "k" })
local function watchTools(player, container)
	container.ChildAdded:connect(function(child)
		if not child:IsA("Tool") and not child:IsA("HopperBin") then return end
		if seenTools[child] then return end
		seenTools[child] = true
		if not guardRateLimit(player, "tools", 15, 10) then
			if buckets["tools" .. tostring(player.userId)].count == 16 then guardFlag(player, "tools", "more than 15 tools in 10s, latest " .. child.Name) end
		end
	end)
end

local function sealPlayer(player)
	pcall(function()
		local backpack = player:FindFirstChild("Backpack")
		if backpack then watchTools(player, backpack) end
		player.ChildAdded:connect(function(child) if child.Name == "Backpack" then watchTools(player, child) end end)
		player.CharacterAdded:connect(function(character) moveState[player] = nil; watchTools(player, character) end)
		if player.Character then watchTools(player, player.Character) end
	end)
end
Players.PlayerAdded:connect(sealPlayer)
for _, player in ipairs(Players:GetPlayers()) do sealPlayer(player) end

Players.PlayerRemoving:connect(function(player)
	moveState[player] = nil
	-- what follows is kept by account, and a newer join of the same account still needs it
	if jarElsewhere(player) then return flushGuard() end
	jarStaff[player.userId] = nil
	jarAdminExempt[player.userId] = nil
	local id = tostring(player.userId)
	for _, k in ipairs({ "remote", "tools", "chat", "admin", "reset", "noclip" }) do
		buckets[k .. id] = nil
		strikes[k .. id] = nil
	end
	flushGuard()
end)

-- Seal's client half (the JARSeal CoreScript module) reports every 5 seconds through SealCheck. The server compares each report with what it knows: a local WalkSpeed, JumpPower or gravity the server never set, or body movers only the client has, are flagged; a known executor window kicks. Staff are only logged. Rules (extra executor names, whether every client must run Seal, whether client mismatches kick) come from the Site when the server starts
local sealRules = { signatures = {}, requireSeal = false, strictClient = false }
pcall(function()
	if "_GAMESERVER_KEY" == "" then return end
	local response = game:HttpPost(url .. "/game/seal/rules", SealHttp:JSONEncode({ key = "_GAMESERVER_KEY" }), true, "application/json")
	local data = SealHttp:JSONDecode(response)
	if type(data) ~= "table" then return end
	if type(data.signatures) == "table" then
		for _, name in ipairs(data.signatures) do
			if type(name) == "string" and #name <= 60 then sealRules.signatures[#sealRules.signatures + 1] = name end
		end
	end
	sealRules.requireSeal = data.requireSeal == true
	sealRules.strictClient = data.strictClient == true
	print(("[Seal]: %d rules loaded from the Site, requireSeal %s, strictClient %s"):format(#sealRules.signatures, tostring(sealRules.requireSeal), tostring(sealRules.strictClient)))
end)
local sealReply = { signatures = sealRules.signatures }
local sealSignatureSet = {}
for _, name in ipairs(sealRules.signatures) do sealSignatureSet[name] = true end

local sealClients = {}
local reportedGuis = {}

local function serverMovers(character)
	local n = 0
	if not character then return 0 end
	for _, part in ipairs(character:GetChildren()) do
		if part:IsA("BasePart") then
			for _, m in ipairs(part:GetChildren()) do
				if m:IsA("BodyVelocity") or m:IsA("BodyGyro") or m:IsA("BodyPosition") or m:IsA("BodyForce") or m:IsA("BodyThrust") then n = n + 1 end
			end
		end
	end
	return n
end

local function sealMismatch(player, client, kind, detail)
	client.mismatch[kind] = (client.mismatch[kind] or 0) + 1
	guardFlag(player, "client", detail)
	-- games' own LocalScripts may change these too (sprinting, dashes, low gravity), so they only count once staff turn on strict client checks on the Site. Three reports in a row (15 seconds) rules out a value the server changed between reports
	if sealRules.strictClient and client.mismatch[kind] >= 3 then guardKick(player, "changed their own game (" .. kind .. ")") end
end

local sealCheck = Instance.new("RemoteFunction")
sealCheck.Name = "SealCheck"
sealCheck.OnServerInvoke = function(player, report)
	-- join verification (when present) decides who the player really is
	if jarVerifiedOk and not jarVerifiedOk(player) then return nil end
	if not guardRateLimit(player, "seal", 3, 4) then return nil end
	local client = sealClients[player]
	if not client then
		client = { mismatch = {} }
		sealClients[player] = client
	end
	client.last = os.time()
	if type(report) ~= "table" or report.v ~= 1 then
		guardFlag(player, "client", "a Seal report in the wrong shape")
		return nil
	end
	client.ok = true

	local hits = type(report.hits) == "table" and report.hits or {}
	for i = 1, math.min(#hits, 8) do
		local name = hits[i]
		if type(name) == "string" then
			guardKick(player, "executor detected (" .. name:sub(1, 40) .. ")")
			return nil
		end
	end
	local guis = type(report.guis) == "table" and report.guis or {}
	for i = 1, math.min(#guis, 8) do
		local name = guis[i]
		if type(name) == "string" then
			name = name:sub(1, 40)
			if sealSignatureSet[name] then
				guardKick(player, "executor detected (" .. name .. ")")
				return nil
			end
			-- unknown windows are the raw material for new rules: staff can turn one into a signature from the anti-cheat log
			local key = tostring(player.userId) .. name
			if not reportedGuis[key] and not sealStockGuis[name] then
				reportedGuis[key] = true
				guardFlag(player, "client", "unknown CoreGui window: " .. name)
			end
		end
	end

	local character = player.Character
	local humanoid = humanoidOf(character)
	if sealFilteringEnabled and humanoid and humanoid.Health > 0 and not sealExempt(player) then
		local ws, jp, grav, movers = tonumber(report.ws), tonumber(report.jp), tonumber(report.grav), tonumber(report.movers)
		if ws and ws >= 0 and ws > humanoid.WalkSpeed + 0.5 then
			sealMismatch(player, client, "walkspeed", ("local WalkSpeed %d, server %d"):format(ws, humanoid.WalkSpeed))
		else
			client.mismatch.walkspeed = 0
		end
		local serverJump = 50
		pcall(function() serverJump = humanoid.JumpPower end)
		if jp and jp >= 0 and jp > serverJump + 0.5 then
			sealMismatch(player, client, "jumppower", ("local JumpPower %d, server %d"):format(jp, serverJump))
		else
			client.mismatch.jumppower = 0
		end
		local serverGravity = -1
		pcall(function() serverGravity = workspace.Gravity end)
		if grav and grav >= 0 and serverGravity >= 0 and math.abs(grav - serverGravity) > 1 then
			sealMismatch(player, client, "gravity", ("local gravity %d, server %d"):format(grav, serverGravity))
		else
			client.mismatch.gravity = 0
		end
		if movers and movers > serverMovers(character) then
			sealMismatch(player, client, "movers", ("%d body movers only on the client (flying)"):format(movers - serverMovers(character)))
		else
			client.mismatch.movers = 0
		end
	end
	return sealReply
end
do
	local robloxStorage = nil
	pcall(function() robloxStorage = game:GetService("RobloxReplicatedStorage") end)
	sealCheck.Parent = robloxStorage or game:GetService("ReplicatedStorage")
end
sealProtected.SealCheck = true

-- a client that reported and then went quiet stopped Seal; one that never reports runs an older client
local sealJoined = {}
Players.PlayerAdded:connect(function(player) sealJoined[player] = os.time() end)
local lastSealSweep = 0
RunService.Heartbeat:connect(function()
	local now = os.time()
	if now == lastSealSweep then return end
	lastSealSweep = now
	for _, player in ipairs(Players:GetPlayers()) do
		local client = sealClients[player]
		local joined = sealJoined[player] or now
		if client and client.ok then
			local quiet = now - client.last
			if quiet > 45 then
				guardKick(player, "Seal stopped responding")
			elseif quiet > 20 then
				guardFlag(player, "client", ("no Seal report for %ds"):format(quiet))
			end
		elseif now - joined > 90 and not (client and client.noted) then
			if not client then client = { mismatch = {} }; sealClients[player] = client end
			client.noted = true
			if sealRules.requireSeal then
				guardKick(player, "this server needs the latest JAR client")
			else
				guardFlag(player, "client", "no Seal reports (older client)")
			end
		end
	end
end)
Players.PlayerRemoving:connect(function(player)
	sealClients[player] = nil
	sealJoined[player] = nil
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

-- JSONEncode refuses any text that is not plain ASCII, so one emoji or accented letter would lose a whole batch or get a message hidden. Text players typed is written as a JSON string here instead, with its UTF-8 left as it is
local function jsonText(text)
	return '"' .. string.gsub(text, '[%c%z"\\]', function(c) return string.format("\\u%04x", string.byte(c)) end) .. '"'
end

local function flushChat()
	if #chatBuffer == 0 then return end
	local batch = chatBuffer
	chatBuffer = {}
	lastChatFlush = os.time()
	local encoded, body = pcall(function()
		local lines = {}
		for i, line in ipairs(batch) do
			local to = line.to and string.format(',"to":%d', line.to) or ""
			lines[i] = string.format('{"user":%d,"time":%d', line.user, line.time) .. to .. ',"text":' .. jsonText(line.text) .. "}"
		end
		return '{"jobId":' .. jsonText(chatJobId) .. ',"messages":[' .. table.concat(lines, ",") .. "]}"
	end)
	if not encoded then
		print("[Orbiter][RCC]: failed to encode chat: " .. tostring(body))
		return
	end
	pcall(function() game:HttpPost("_CHATLOG_URL", body, true, "text/json") end)
end

local function logChat(player, message, recipient)
	local line = { user = player.userId, text = message, time = os.time() }
	if recipient then line.to = recipient.userId end
	chatBuffer[#chatBuffer + 1] = line
	if #chatBuffer >= 100 then flushChat() end
end

local function logChatOf(player)
	player.Chatted:connect(function(message, recipient) logChat(player, message, recipient) end)
end

Players.PlayerAdded:connect(logChatOf)
for _, player in ipairs(Players:GetPlayers()) do logChatOf(player) end

-- a leaving player's last words go out straight away, in case they were the last one and the server closes
Players.PlayerRemoving:connect(function() flushChat() end)

RunService.Heartbeat:connect(function()
	if #chatBuffer > 0 and os.time() - lastChatFlush >= 5 then flushChat() end
end)

-- shared by the chat filter and the admin panel: muted players, and the admin chat command handler, which is set further down. jarStaff and jarAdminExempt are declared by Seal above; the admin panel fills them
local jarMuted = {}
local adminChatCommand = nil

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

-- whether the Site answered, and the filtered text, which is all # when it didn't
local function askFilter(userId, message)
	local ok, filtered = pcall(function()
		local body = '{"text":' .. jsonText(message) .. string.format(',"userId":%d}', userId)
		local response = HttpService:JSONDecode(game:HttpPost(url .. "/moderation/filtertext", body, true, "application/json"))
		return response.data.white
	end)
	if ok and type(filtered) == "string" then return true, filtered end
	print("[Orbiter][RCC]: chat filter failed: " .. tostring(filtered))
	return false, hideAll(message)
end

local function filterChat(player, message)
	local _, filtered = askFilter(player.userId, message)
	return filtered
end

-- text a game itself asks to have filtered, such as a sign or a pet's name. The engine's own functions for this always fail here, as they build an address it then refuses, so a rewritten place's scripts ask this instead (JARModern.lua, in the Site). It is in ServerStorage, where players can't reach it
local gameFilter = Instance.new("BindableFunction")
gameFilter.Name = "JARFilterText"
-- each request holds up the whole server, and games ask for the same text again and again
local filteredTexts, filteredCount = {}, 0
function gameFilter.OnInvoke(text, player)
	text = tostring(text)
	local userId = 0
	pcall(function() userId = player.userId end)
	local key = userId .. ":" .. text
	if filteredTexts[key] then return filteredTexts[key] end
	local parts = {}
	local rest = text
	while #rest > 0 do
		-- the Site reads up to 1000 characters at a time
		local cut = 900
		while cut > 0 and (rest:byte(cut + 1) or 0) >= 128 and rest:byte(cut + 1) < 192 do cut = cut - 1 end
		parts[#parts + 1] = rest:sub(1, cut)
		rest = rest:sub(cut + 1)
	end
	local failed = false
	for i, part in ipairs(parts) do
		if part:find("%S") then
			local ok, filtered = askFilter(userId, part)
			failed = failed or not ok
			parts[i] = filtered
		end
	end
	local answer = table.concat(parts)
	if not failed then
		if filteredCount >= 500 then filteredTexts, filteredCount = {}, 0 end
		filteredTexts[key] = answer
		filteredCount = filteredCount + 1
	end
	return answer
end
pcall(function() gameFilter.Parent = game:GetService("ServerStorage") end)

local function fireChat(fire)
	local ok, err = pcall(fire)
	if not ok then print("[Orbiter][RCC]: sending filtered chat failed: " .. tostring(err)) end
end

-- a client whose own chat doesn't know JARFilteredChat can't show it, and game scripts can't reach RobloxReplicatedStorage to help. So a script on such a client fires JARChatCopy once to ask, and from then on gets a copy of each filtered message its player may see. Nobody else is sent one
local chatCopy = Instance.new("RemoteEvent")
chatCopy.Name = "JARChatCopy"
local wantsChatCopy = {}
chatCopy.OnServerEvent:connect(function(player) wantsChatCopy[player] = true end)
Players.PlayerRemoving:connect(function(player) wantsChatCopy[player] = nil end)
chatCopy.Parent = game:GetService("ReplicatedStorage")

local function sendChatCopy(to, player, filtered, chatType)
	-- the client has already shown its player's own message
	if to ~= player and wantsChatCopy[to] then
		fireChat(function() chatCopy:FireClient(to, player, filtered, chatType) end)
	end
end

-- chatType is "All", "Team", or "Whisper". direct: the message came through JARPrivateChat, so clients have no raw copy of it to wait for
local function passOnChat(chatType, player, message, target, direct)
	if type(message) ~= "string" or message == "" then return end
	-- muted players are heard by nobody, and staff commands are run rather than shown
	if jarMuted[player.userId] then return end
	if adminChatCommand and adminChatCommand(player, message) then return end
	-- Seal: each message waits on the Site's filter, which holds up the whole server, so a player gets 6 messages every 10 seconds and longer ones are cut to the 2016 chat box's 200 characters
	if not sealExempt(player) and not guardRateLimit(player, "chat", 6, 10) then
		local count = buckets["chat" .. tostring(player.userId)].count
		if count == 7 then guardFlag(player, "chatSpam", "more than 6 messages in 10s") end
		if count > 40 then guardKick(player, "chat spam") end
		return
	end
	if #message > 200 then
		-- never cut through the middle of a character: bytes 128 to 191 carry on the one before
		local cut = 200
		while cut > 0 and (message:byte(cut + 1) or 0) >= 128 and message:byte(cut + 1) < 192 do cut = cut - 1 end
		message = message:sub(1, cut)
	end
	local filtered = filterChat(player, message)
	if chatType == "Whisper" and target then
		fireChat(function() filteredChat:FireClient(player, player, filtered, chatType, target, direct) end)
		if target ~= player then fireChat(function() filteredChat:FireClient(target, player, filtered, chatType, target, direct) end) end
		sendChatCopy(target, player, filtered, chatType)
	elseif chatType == "Team" then
		for _, other in ipairs(Players:GetPlayers()) do
			if not other.Neutral and other.TeamColor == player.TeamColor then
				fireChat(function() filteredChat:FireClient(other, player, filtered, chatType, nil, direct) end)
				sendChatCopy(other, player, filtered, chatType)
			end
		end
	else
		fireChat(function() filteredChat:FireAllClients(player, filtered, "All") end)
		for _, other in ipairs(Players:GetPlayers()) do sendChatCopy(other, player, filtered, "All") end
	end
end

-- each player's Chatted fires on the server (the chat log relies on it), while Players.PlayerChatted seems not to (chat never reached clients when it was relied on). Whispers and team chat come through JARPrivateChat below, but older clients still send team chat this way, and Chatted can't tell it apart, so that goes to everyone
local function filterChatOf(player)
	player.Chatted:connect(function(message, recipient)
		passOnChat(recipient and "Whisper" or "All", player, message, recipient)
	end)
end
Players.PlayerAdded:connect(filterChatOf)
for _, player in ipairs(Players:GetPlayers()) do filterChatOf(player) end

-- whispers and team chat. The engine never hands a whisper to the server's Chatted, so it reached nobody, and team chat comes out of Chatted looking like any other message, so everyone saw it. The client's chat sends both here instead. RobloxReplicatedStorage keeps it out of game scripts' reach
local privateChat = Instance.new("RemoteEvent")
privateChat.Name = "JARPrivateChat"
privateChat.OnServerEvent:connect(function(player, chatType, message, target)
	if type(message) ~= "string" or message == "" or #message > 1000 then return end
	if chatType == "Whisper" then
		if type(target) ~= "userdata" or target == player then return end
		local here = false
		for _, other in ipairs(Players:GetPlayers()) do here = here or other == target end
		if not here then return end
	elseif chatType == "Team" then
		if player.Neutral then return end
		target = nil
	else
		return
	end
	-- well above what the chat's own limit lets through, so a flood doesn't fill the chat log
	if not guardRateLimit(player, "privateChat", 20, 10) then return end
	logChat(player, message, target)
	passOnChat(chatType, player, message, target, true)
end)
privateChat.Parent = chatEventParent

-- in-game admin panel: staff open it with their key (F2 by default) or by saying ";admin", and can also type commands in chat with their prefix (";" by default) or "/" (";kick name reason", "/fly me"). The panel and chat only ask; every command goes to the Site's /game/admin/command, which checks the staff member's role and each target's rank, records moderation and the audit log, and answers with the players it may be applied to. Only then does the host act, so an exploiter calling JARAdmin gets nothing the Site would not allow. The acting player always comes from the Player that invoked the remote
-- jarStaff and jarAdminExempt are declared by Seal, and jarMuted and adminChatCommand just before the chat filter
local adminHolder = nil
pcall(function() adminHolder = game:GetService("RobloxReplicatedStorage") end)
if not adminHolder then adminHolder = game:GetService("ReplicatedStorage") end

local adminRemote = Instance.new("RemoteFunction")
adminRemote.Name = "JARAdmin"
adminRemote.Parent = adminHolder
local adminNotice = Instance.new("RemoteEvent")
adminNotice.Name = "JARAdminNotice"
adminNotice.Parent = adminHolder

local adminFrozen = {}
local adminGod = {}
local adminJailed = {}
local adminFlying = {}
local adminLocked = false
local adminLastLoad = {}
local adminJobId = ""
pcall(function() adminJobId = game.JobId end)

local adminKey = "_GAMESERVER_KEY"

local function adminPost(path, payload)
	if adminKey == "" then return nil end
	payload.key = adminKey
	local ok, result = pcall(function()
		return HttpService:JSONDecode(game:HttpPost(url .. path, HttpService:JSONEncode(payload), true, "application/json"))
	end)
	if ok and type(result) == "table" then return result end
	print("[Orbiter][RCC]: admin request " .. path .. " failed: " .. tostring(result))
	return nil
end

-- staff powers need a player the Site has verified at join (jarVerify, from the join verification, which asks the Site if it has not yet), even while verification only logs elsewhere: the 2016 client picks its own userId, so without it a modified client could join as the Owner and use their site powers. Without the join verification in this script, jarVerify is nil and the panel stays off
local function adminVerified(player)
	return jarVerify ~= nil and jarVerify(player) == true
end

local adminPrefixes = { [";"] = true, [":"] = true, ["!"] = true, ["."] = true, ["-"] = true, ["/"] = true }

-- asks the Site which commands a player's role allows; most players get none and so no panel
local function adminLoadStaff(player)
	adminLastLoad[player.userId] = os.time()
	if not adminVerified(player) then
		jarStaff[player.userId] = nil
		return
	end
	local result = adminPost("/game/admin/staff", { player = player.userId })
	local list = result and type(result.commands) == "table" and result.commands or {}
	local seal = result ~= nil and result.seal == true
	if #list == 0 and not seal then
		jarStaff[player.userId] = nil
		return
	end
	local commands = {}
	local aliases = {}
	local perms = {}
	for _, command in ipairs(list) do
		if type(command) == "table" and type(command.name) == "string" then
			commands[command.name] = command
			aliases[command.name] = command.name
			if type(command.aliases) == "table" then
				for _, alias in ipairs(command.aliases) do
					if type(alias) == "string" then aliases[alias] = command.name end
				end
			end
			if type(command.permission) == "string" then perms[command.permission] = true end
		end
	end
	local prefs = type(result.prefs) == "table" and result.prefs or {}
	if not adminPrefixes[prefs.prefix] then prefs.prefix = ";" end
	jarStaff[player.userId] = {
		level = tonumber(result.level) or 1,
		role = tostring(result.role or "Staff"),
		perms = perms,
		commands = commands,
		aliases = aliases,
		list = list,
		seal = seal,
		prefs = prefs,
	}
end

local function adminCharacterParts(player)
	local character = player.Character
	if not character then return nil end
	local humanoid = character:FindFirstChild("Humanoid")
	local root = character:FindFirstChild("HumanoidRootPart") or character:FindFirstChild("Torso")
	return character, humanoid, root
end

local function adminNotify(player, kind, text, from)
	pcall(function() adminNotice:FireClient(player, kind, text, from or "") end)
end

jarNotify = adminNotify

local function adminNotifyAll(kind, text, from)
	for _, player in ipairs(Players:GetPlayers()) do adminNotify(player, kind, text, from) end
end

local function adminWalk(object, fn)
	for _, child in ipairs(object:GetChildren()) do
		fn(child)
		adminWalk(child, fn)
	end
end

local function adminSetVisible(character, visible)
	adminWalk(character, function(child)
		if child:IsA("BasePart") and child.Name ~= "HumanoidRootPart" then
			child.Transparency = visible and 0 or 1
		elseif child:IsA("Decal") then
			child.Transparency = visible and 0 or 1
		end
	end)
end

local function adminRemoveNamed(character, name)
	adminWalk(character, function(child)
		if child.Name == name then pcall(function() child:Destroy() end) end
	end)
end

local function adminAddEffect(character, className, name)
	local torso = character:FindFirstChild("Torso") or character:FindFirstChild("HumanoidRootPart")
	if not torso then return end
	adminRemoveNamed(character, name)
	local effect = Instance.new(className)
	effect.Name = name
	effect.Parent = torso
	return effect
end

-- a cage of 6 anchored see-through walls around where the player stands
local function adminJail(player, root)
	if adminJailed[player.userId] then return end
	local model = Instance.new("Model")
	model.Name = "JARJail_" .. tostring(player.Name)
	local centre = root.Position
	local walls = {
		{ Vector3.new(0, -3.5, 0), Vector3.new(8, 1, 8) },
		{ Vector3.new(0, 5.5, 0), Vector3.new(8, 1, 8) },
		{ Vector3.new(4.5, 1, 0), Vector3.new(1, 10, 8) },
		{ Vector3.new(-4.5, 1, 0), Vector3.new(1, 10, 8) },
		{ Vector3.new(0, 1, 4.5), Vector3.new(8, 10, 1) },
		{ Vector3.new(0, 1, -4.5), Vector3.new(8, 10, 1) },
	}
	for _, wall in ipairs(walls) do
		local part = Instance.new("Part")
		part.Anchored = true
		part.Locked = true
		part.FormFactor = Enum.FormFactor.Custom
		part.Size = wall[2]
		part.CFrame = CFrame.new(centre + wall[1])
		part.BrickColor = BrickColor.new("Really black")
		part.Transparency = 0.6
		part.TopSurface = Enum.SurfaceType.Smooth
		part.BottomSurface = Enum.SurfaceType.Smooth
		part.Parent = model
	end
	model.Parent = workspace
	adminJailed[player.userId] = { model = model, centre = centre }
end

local function adminUnjail(id)
	local jail = adminJailed[id]
	if not jail then return end
	adminJailed[id] = nil
	pcall(function() jail.model:Destroy() end)
end

local function adminGiveBtools(player)
	local backpack = player:FindFirstChild("Backpack")
	if not backpack then return end
	for _, binType in ipairs({ Enum.BinType.Clone, Enum.BinType.Hammer, Enum.BinType.GameTool }) do
		local bin = Instance.new("HopperBin")
		bin.BinType = binType
		bin.Parent = backpack
	end
end

-- which players a staff member means: "me", "all", "others", or names (or the start of names), comma separated; or a list of userIds from the panel
local function adminResolveTargets(actor, spec)
	local found = {}
	local seen = {}
	local function add(player)
		if player and not seen[player] then
			seen[player] = true
			table.insert(found, player)
		end
	end
	if type(spec) == "table" then
		for i, id in ipairs(spec) do
			if i > 100 then break end
			if type(id) == "number" then add(Players:GetPlayerByUserId(id)) end
		end
		return found
	end
	if type(spec) ~= "string" then return found end
	for word in string.gmatch(string.lower(spec), "[^,%s]+") do
		if word == "me" then
			add(actor)
		elseif word == "all" then
			for _, player in ipairs(Players:GetPlayers()) do add(player) end
		elseif word == "others" then
			for _, player in ipairs(Players:GetPlayers()) do
				if player ~= actor then add(player) end
			end
		else
			local exact = nil
			local partial = nil
			for _, player in ipairs(Players:GetPlayers()) do
				local name = string.lower(player.Name)
				if name == word then exact = player end
				if not partial and string.sub(name, 1, #word) == word then partial = player end
			end
			add(exact or partial)
		end
	end
	return found
end

-- carries out a command the Site allowed, on the players it named
local function adminApply(actor, name, players, params, destination)
	local reason = type(params.reason) == "string" and params.reason or ""
	local text = type(params.text) == "string" and params.text or ""
	if name == "announce" then adminNotifyAll("announce", text, actor.Name) return end
	if name == "hint" then adminNotifyAll("hint", text, actor.Name) return end
	-- every server, this one included, shows it when it next asks the Site
	if name == "gannounce" then return end
	if name == "lock" then adminLocked = true return end
	if name == "unlock" then adminLocked = false return end
	if name == "shutdown" then
		local message = "This server was closed by staff" .. (reason ~= "" and (": " .. reason) or "")
		for _, player in ipairs(Players:GetPlayers()) do pcall(function() player:Kick(message) end) end
		pcall(function() game:HttpPost("_HOSTPING_URL", "Unoccupied", true, "text/json") end)
		return
	end

	local _, _, actorRoot = adminCharacterParts(actor)
	local _, _, destinationRoot = nil, nil, nil
	if destination then _, _, destinationRoot = adminCharacterParts(destination) end
	for index, player in ipairs(players) do
		local character, humanoid, root = adminCharacterParts(player)
		local id = player.userId
		if name == "kick" then
			pcall(function() player:Kick("You were removed by staff: " .. reason) end)
		elseif name == "ban" then
			pcall(function() player:Kick(reason) end)
		elseif name == "warn" then
			adminNotify(player, "warn", reason, actor.Name)
		elseif name == "mute" then
			jarMuted[id] = true
			adminNotify(player, "notice", "You have been muted by staff.")
		elseif name == "unmute" then
			jarMuted[id] = nil
			adminNotify(player, "notice", "You can chat again.")
		elseif name == "freeze" then
			adminFrozen[id] = true
			if root then root.Anchored = true end
			if character and character:FindFirstChild("Torso") then character.Torso.Anchored = true end
		elseif name == "thaw" then
			adminFrozen[id] = nil
			if root then root.Anchored = false end
			if character and character:FindFirstChild("Torso") then character.Torso.Anchored = false end
		elseif name == "jail" then
			if root then adminJail(player, root) end
		elseif name == "unjail" then
			adminUnjail(id)
		elseif name == "goto" then
			if root and actorRoot then
				jarAdminExempt[actor.userId] = math.max(jarAdminExempt[actor.userId] or 0, os.time() + 5)
				actorRoot.CFrame = root.CFrame * CFrame.new(0, 0, 4)
			end
			break
		elseif name == "bring" or name == "tp" then
			local to = name == "bring" and actorRoot or destinationRoot
			if root and to and player ~= (name == "bring" and actor or destination) then
				jarAdminExempt[id] = math.max(jarAdminExempt[id] or 0, os.time() + 5)
				root.CFrame = to.CFrame * CFrame.new((index % 5 - 2) * 3, 0, -4 - math.floor(index / 5) * 3)
			end
		elseif name == "kill" then
			adminGod[id] = nil
			if humanoid then humanoid.MaxHealth = 100 humanoid.Health = 0 end
			if character then pcall(function() character:BreakJoints() end) end
		elseif name == "respawn" then
			pcall(function() player:LoadCharacter() end)
		elseif name == "refresh" then
			local at = root and root.CFrame
			pcall(function() player:LoadCharacter() end)
			local _, _, newRoot = adminCharacterParts(player)
			if at and newRoot then
				jarAdminExempt[id] = math.max(jarAdminExempt[id] or 0, os.time() + 5)
				newRoot.CFrame = at
			end
		elseif name == "heal" then
			if humanoid then humanoid.Health = humanoid.MaxHealth end
		elseif name == "god" then
			adminGod[id] = true
			if humanoid then humanoid.MaxHealth = math.huge humanoid.Health = math.huge end
		elseif name == "ungod" then
			adminGod[id] = nil
			if humanoid then humanoid.MaxHealth = 100 humanoid.Health = 100 end
		elseif name == "ff" then
			if character then
				local field = Instance.new("ForceField")
				field.Name = "JARAdminForceField"
				field.Parent = character
			end
		elseif name == "unff" then
			if character then
				for _, child in ipairs(character:GetChildren()) do
					if child:IsA("ForceField") then child:Destroy() end
				end
			end
		elseif name == "speed" then
			if humanoid and type(params.number) == "number" then
				humanoid.WalkSpeed = params.number
				jarAdminExempt[id] = math.huge
			end
		elseif name == "jump" then
			if humanoid and type(params.number) == "number" then
				pcall(function() humanoid.JumpPower = params.number end)
				jarAdminExempt[id] = math.huge
			end
		elseif name == "fly" or name == "noclip" then
			-- the player's own client moves their character, so flying and noclip run there; Seal leaves them alone until they respawn or leave
			if name == "fly" then adminFlying[id] = true end
			jarAdminExempt[id] = math.huge
			adminNotify(player, name, "")
		elseif name == "unfly" or name == "clip" then
			if name == "unfly" then adminFlying[id] = nil end
			jarAdminExempt[id] = os.time() + 10
			adminNotify(player, name, "")
		elseif name == "invisible" then
			if character then adminSetVisible(character, false) end
		elseif name == "visible" then
			if character then adminSetVisible(character, true) end
		elseif name == "sparkles" then
			if character then adminAddEffect(character, "Sparkles", "JARAdminSparkles") end
		elseif name == "unsparkles" then
			if character then adminRemoveNamed(character, "JARAdminSparkles") end
		elseif name == "fire" then
			if character then adminAddEffect(character, "Fire", "JARAdminFire") end
		elseif name == "unfire" then
			if character then adminRemoveNamed(character, "JARAdminFire") end
		elseif name == "smoke" then
			if character then adminAddEffect(character, "Smoke", "JARAdminSmoke") end
		elseif name == "unsmoke" then
			if character then adminRemoveNamed(character, "JARAdminSmoke") end
		elseif name == "light" then
			if character then
				local light = adminAddEffect(character, "PointLight", "JARAdminLight")
				if light then light.Range = 16 light.Brightness = 2 end
			end
		elseif name == "unlight" then
			if character then adminRemoveNamed(character, "JARAdminLight") end
		elseif name == "sit" then
			if humanoid then humanoid.Sit = true end
		elseif name == "trip" then
			if root then
				jarAdminExempt[id] = math.max(jarAdminExempt[id] or 0, os.time() + 5)
				root.CFrame = root.CFrame * CFrame.Angles(math.pi / 2, 0, 0)
			end
		elseif name == "spin" then
			if character then
				local spin = adminAddEffect(character, "BodyAngularVelocity", "JARAdminSpin")
				if spin then
					spin.MaxTorque = Vector3.new(0, math.huge, 0)
					spin.AngularVelocity = Vector3.new(0, 20, 0)
				end
				jarAdminExempt[id] = math.huge
			end
		elseif name == "unspin" then
			if character then adminRemoveNamed(character, "JARAdminSpin") end
			jarAdminExempt[id] = os.time() + 10
		elseif name == "explode" then
			if root then
				adminGod[id] = nil
				if humanoid then humanoid.MaxHealth = 100 end
				local explosion = Instance.new("Explosion")
				explosion.Position = root.Position
				explosion.Parent = workspace
			end
		elseif name == "btools" then
			adminGiveBtools(player)
		elseif name == "sealexempt" then
			jarAdminExempt[id] = math.huge
		elseif name == "sealunexempt" then
			jarAdminExempt[id] = nil
		end
	end
end

local adminArgKeys = { reason = 300, duration = 20, text = 200, username = 40 }

local function adminHasArg(command, wanted)
	for _, arg in ipairs(command.args or {}) do
		if arg == wanted then return true end
	end
	return false
end

-- runs one command for a staff member, from the panel or chat
local function adminRun(actor, name, targetSpec, rawArgs)
	local staff = jarStaff[actor.userId]
	if not staff or not adminVerified(actor) then return { ok = false, message = "Only staff can use admin commands" } end
	if type(name) ~= "string" then return { ok = false, message = "Unknown command" } end
	name = staff.aliases[string.lower(name)] or name
	if not staff.commands[name] then
		return { ok = false, message = "Your role cannot use that command" }
	end
	if guardRateLimit and not guardRateLimit(actor, "admin", 10, 10) then
		return { ok = false, message = "Slow down a little" }
	end

	-- every argument is checked here, whatever the client sent
	local args = {}
	if type(rawArgs) == "table" then
		for key, max in pairs(adminArgKeys) do
			local value = rawArgs[key]
			if type(value) == "string" then args[key] = string.sub(value, 1, max) end
		end
		if type(rawArgs.number) == "number" and rawArgs.number == rawArgs.number then args.number = rawArgs.number end
	end

	local command = staff.commands[name]
	local targets = {}
	if adminHasArg(command, "players") then
		local players = adminResolveTargets(actor, targetSpec)
		if #players == 0 then return { ok = false, message = "No matching players in this server" } end
		for _, player in ipairs(players) do table.insert(targets, player.userId) end
	end
	local destination = nil
	if adminHasArg(command, "destination") then
		local spec = type(rawArgs) == "table" and rawArgs.destination
		if type(spec) == "number" then spec = { spec } end
		destination = adminResolveTargets(actor, spec)[1]
		if not destination then return { ok = false, message = "Pick a player to teleport to" } end
	end

	local result = adminPost("/game/admin/command", {
		actor = actor.userId,
		command = name,
		targets = targets,
		args = args,
		placeId = _PLACE_ID,
	})
	if not result then return { ok = false, message = "The site could not be reached. Nothing was done." } end
	local message = tostring(result.message or "")
	if type(result.refused) == "table" and #result.refused > 0 then
		local names = {}
		for _, refused in ipairs(result.refused) do
			if type(refused) == "table" then table.insert(names, tostring(refused.username)) end
		end
		message = message .. " (skipped " .. table.concat(names, ", ") .. ": ranked too high)"
	end
	if result.ok ~= true then return { ok = false, message = message } end

	local allowed = {}
	if type(result.targets) == "table" then
		for _, id in ipairs(result.targets) do
			local player = type(id) == "number" and Players:GetPlayerByUserId(id)
			if player then table.insert(allowed, player) end
		end
	end
	local ok, err = pcall(adminApply, actor, name, allowed, type(result.params) == "table" and result.params or {}, destination)
	if not ok then
		print("[Orbiter][RCC]: admin command " .. name .. " failed: " .. tostring(err))
		return { ok = false, message = "Recorded on the site, though the server could not finish it: " .. tostring(err) }
	end
	return { ok = true, message = message }
end

local function adminWhoami(staff)
	return { role = staff.role, level = staff.level, commands = staff.list, seal = staff.seal, prefs = staff.prefs }
end

adminRemote.OnServerInvoke = function(player, action, name, targets, args)
	if not adminVerified(player) then return nil end
	if action == "whoami" then
		local staff = jarStaff[player.userId]
		if not staff and os.time() - (adminLastLoad[player.userId] or 0) >= 5 then
			adminLoadStaff(player)
			staff = jarStaff[player.userId]
		end
		if not staff then return nil end
		return adminWhoami(staff)
	end
	local staff = jarStaff[player.userId]
	if not staff then return nil end
	if action == "state" then
		local muted = {}
		for id in pairs(jarMuted) do muted[id] = true end
		local frozen = {}
		for id in pairs(adminFrozen) do frozen[id] = true end
		local god = {}
		for id in pairs(adminGod) do god[id] = true end
		local jailed = {}
		for id in pairs(adminJailed) do jailed[id] = true end
		local flying = {}
		for id in pairs(adminFlying) do flying[id] = true end
		local exempt = {}
		for id, untilTime in pairs(jarAdminExempt) do
			if untilTime == math.huge then exempt[id] = true end
		end
		return { muted = muted, frozen = frozen, god = god, jailed = jailed, flying = flying, sealExempt = exempt, locked = adminLocked }
	end
	if action == "run" then
		local ok, result = pcall(adminRun, player, name, targets, args)
		if ok then return result end
		print("[Orbiter][RCC]: admin run failed: " .. tostring(result))
		return { ok = false, message = "Something went wrong on the server" }
	end
	if action == "seal" then
		if not staff.seal then return nil end
		if guardRateLimit and not guardRateLimit(player, "adminseal", 6, 10) then return nil end
		return adminPost("/game/admin/seal", { actor = player.userId, jobId = adminJobId, placeId = _PLACE_ID })
	end
	if action == "setprefs" then
		if type(name) ~= "table" then return nil end
		if guardRateLimit and not guardRateLimit(player, "adminprefs", 5, 10) then return nil end
		local prefs = {}
		if type(name.prefix) == "string" and adminPrefixes[name.prefix] then prefs.prefix = name.prefix end
		if type(name.key) == "string" and #name.key <= 20 then prefs.key = name.key end
		if type(name.opacity) == "number" and name.opacity == name.opacity then prefs.opacity = name.opacity end
		if type(name.confirm) == "boolean" then prefs.confirm = name.confirm end
		local result = adminPost("/game/admin/prefs", { player = player.userId, prefs = prefs })
		if result and type(result.prefs) == "table" then
			staff.prefs = result.prefs
			return adminWhoami(staff)
		end
		return nil
	end
	return nil
end

-- the 2016 chat's own slash commands, which "/" leaves to the chat (they are whispers, team chat, emotes, and the like)
local adminChatOwned = { w = true, whisper = true, t = true, team = true, a = true, all = true, s = true, say = true, e = true, emote = true, help = true, ["?"] = true, block = true, unblock = true, console = true }

-- chat commands (the chat filter calls this first, so commands are never shown to other players): ";kick name reason", ";ban name 1d reason", "/speed me 50", ";announce text", ";unban name", ";admin". "/mute" and "/unmute" are the admin ones for staff
adminChatCommand = function(player, message)
	local staff = jarStaff[player.userId]
	if not staff then return false end
	local first = string.sub(message, 1, 1)
	if first ~= "/" and first ~= staff.prefs.prefix then return false end
	if not adminVerified(player) then return false end
	local words = {}
	for word in string.gmatch(string.sub(message, 2), "%S+") do table.insert(words, word) end
	local typed = string.lower(words[1] or "")
	if typed == "" then return first ~= "/" end
	if first == "/" and adminChatOwned[typed] then return false end
	if typed == "admin" or typed == "cmds" or typed == "commands" or typed == "panel" then
		adminNotify(player, "open", "")
		return true
	end
	local name = staff.aliases[typed]
	local command = name and staff.commands[name]
	if not command then
		-- an unknown "/" word is ordinary chat, such as "/shrug"; with their own prefix it is a typo
		if first == "/" then return false end
		adminNotify(player, "result", "Unknown or not allowed: " .. first .. typed)
		return true
	end
	local index = 2
	local targetSpec = nil
	local args = {}
	for _, arg in ipairs(command.args or {}) do
		if arg == "players" then
			targetSpec = words[index] or ""
			index = index + 1
		elseif arg == "destination" then
			args.destination = words[index] or ""
			index = index + 1
		elseif arg == "duration" or arg == "username" then
			args[arg] = words[index]
			index = index + 1
		elseif arg == "number" then
			args.number = tonumber(words[index])
			index = index + 1
		elseif arg == "reason" or arg == "text" then
			args[arg] = table.concat(words, " ", index)
			index = #words + 1
		end
	end
	local result = adminRun(player, name, targetSpec, args)
	adminNotify(player, "result", (result.ok and "" or "Refused: ") .. tostring(result.message))
	return true
end

-- announcements staff send to every game server: asked for every 8 seconds; the first answer only says where the list is up to, so a new server does not replay old ones
local adminAnnounceSeen = -1
local adminAnnounceAsked = 0
RunService.Heartbeat:connect(function()
	if os.time() - adminAnnounceAsked < 8 then return end
	adminAnnounceAsked = os.time()
	local result = adminPost("/game/admin/announcements", { since = adminAnnounceSeen })
	if not result then return end
	if type(result.announcements) == "table" then
		for _, item in ipairs(result.announcements) do
			if type(item) == "table" and type(item.text) == "string" then
				adminNotifyAll("global", item.text, tostring(item.from or ""))
			end
		end
	end
	if type(result.latest) == "number" then adminAnnounceSeen = result.latest end
end)

local function adminWatch(player)
	if adminLocked and not jarStaff[player.userId] then
		adminLoadStaff(player)
		if not jarStaff[player.userId] then
			pcall(function() player:Kick("This server is locked by staff. Try another server.") end)
			return
		end
	end
	if not jarStaff[player.userId] then adminLoadStaff(player) end
	player.CharacterAdded:connect(function()
		-- a respawn ends god mode, freezing, flying, and admin-set speed, as the old character is gone; a jailed player goes back in the cage
		local id = player.userId
		adminGod[id] = nil
		adminFrozen[id] = nil
		if adminFlying[id] then
			adminFlying[id] = nil
			jarAdminExempt[id] = os.time() + 10
		end
		local jail = adminJailed[id]
		if jail then
			local character = player.Character
			local root = character and (character:FindFirstChild("HumanoidRootPart") or character:FindFirstChild("Torso"))
			if root then
				jarAdminExempt[id] = math.max(jarAdminExempt[id] or 0, os.time() + 5)
				root.CFrame = CFrame.new(jail.centre)
			end
		end
	end)
end

Players.PlayerAdded:connect(adminWatch)
for _, player in ipairs(Players:GetPlayers()) do adminWatch(player) end
Players.PlayerRemoving:connect(function(player)
	if jarElsewhere(player) then return end
	local id = player.userId
	adminFrozen[id] = nil
	adminGod[id] = nil
	adminFlying[id] = nil
	adminLastLoad[id] = nil
	adminUnjail(id)
	jarMuted[id] = nil
end)

ScriptContext:SetTimeout(10)
ScriptContext.ScriptsDisabled = false

-- CoreGUI years: each year's own in-game interface. The JARYearRunner LocalScript, with each year's ModuleScripts inside it, goes into StarterPlayerScripts and draws the year the player picked, using what the client's JARYearGui CoreScript shares with it. They come from the Site, so a new year needs no client build, and the server compiles them, because the 0.271 client has no Lua compiler. They run as game scripts, as the client decodes server-compiled modules wrong when a CoreScript requires them. Without them the client recolours its 2016 interface instead
do
	local ok, err = pcall(function()
		-- the Orbiter saves them into RCC's content folder before the server starts, as this RCC does not load models over http here
		local objs = game:GetObjects("rbxasset://jaryears.rbxmx")
		if not objs or not objs[1] then error("no objects in rbxasset://jaryears.rbxmx") end
		local runner = objs[1]
		if not runner:IsA("LocalScript") then error("expected the JARYearRunner LocalScript, got a " .. runner.ClassName) end
		local sp = game:GetService("StarterPlayer")
		local sps = sp:FindFirstChild("StarterPlayerScripts")
		if not sps then sps = Instance.new("StarterPlayerScripts"); sps.Parent = sp end
		runner.Name = "JARYearRunner"
		runner.Parent = sps
		local names = {}
		for _, child in ipairs(runner:GetChildren()) do table.insert(names, child.Name) end
		print("[JAR] CoreGUI year packages loaded: " .. table.concat(names, ", "))
	end)
	if not ok then print("[JAR] CoreGUI year packages failed to load: " .. tostring(err)) end
end

-- Spawning in games that send their map in pieces (StreamingEnabled). The character can arrive before the ground under it, and the player's own client moves it, so on a slow join it fell out of the map and died before the game was even on screen. The character is held still where it spawns until the player's client has the ground that the server sees below it. The client can only say that it's ready, which lets go of its own character and nothing else
pcall(function()
	if not workspace.StreamingEnabled then return end
	local floorWait = 60 -- in seconds, for a client that never answers
	local held = {}

	-- the same as in the client's half below. Ground further down than this counts as none, as the game means the character to fall
	local function floorBelow(root, character)
		local ignored = { character }
		-- what doesn't collide holds nobody up
		for _ = 1, 10 do
			local part, at = workspace:FindPartOnRayWithIgnoreList(Ray.new(root.Position, Vector3.new(0, -300, 0)), ignored)
			if not part then return nil end
			if part.CanCollide then return at.Y end
			ignored[#ignored + 1] = part
		end
		return nil
	end

	local ready = Instance.new("RemoteEvent")
	ready.Name = "JARFloorReady"
	ready.Parent = game:GetService("ReplicatedStorage")

	local function letGo(player)
		local was = held[player]
		held[player] = nil
		if not was then return end
		pcall(function() was.floor:Destroy() end)
		pcall(function() was.root.Anchored = false end)
	end

	local function hold(player, character)
		letGo(player)
		local root = character:FindFirstChild("HumanoidRootPart") or character:FindFirstChild("Torso")
		if not root or root.Anchored then return end
		root.Anchored = true
		held[player] = { root = root, character = character, since = tick() }
	end

	local function watch(player)
		player.CharacterAdded:connect(function(character) hold(player, character) end)
		if player.Character then hold(player, player.Character) end
	end
	Players.PlayerAdded:connect(watch)
	for _, player in ipairs(Players:GetPlayers()) do watch(player) end
	Players.PlayerRemoving:connect(function(player) held[player] = nil end)

	ready.OnServerEvent:connect(function(player, character, y)
		local now = held[player]
		if not now or character ~= now.character or type(y) ~= "number" or not now.floor then return end
		if y > now.floor.Value - 3 then letGo(player) end
	end)

	-- the character is only put on its spawn after CharacterAdded, and a game may move it again, so the ground is looked for until the client is ready
	RunService.Heartbeat:connect(function()
		for player, now in pairs(held) do
			-- whatever goes wrong here, the character is let go
			local ok, y = pcall(floorBelow, now.root, now.character)
			if not ok or not y or not now.root.Parent or tick() - now.since > floorWait then
				letGo(player)
			elseif now.floor then
				now.floor.Value = y
			else
				now.floor = Instance.new("NumberValue")
				now.floor.Name = "JARFloor"
				now.floor.Value = y
				now.floor.Parent = now.character
			end
		end
	end)

	local client = Instance.new("LocalScript")
	client.Name = "JARFloorWait"
	client.Source = [[
local function floorBelow(root, character)
	local ignored = { character }
	-- what doesn't collide holds nobody up
	for _ = 1, 10 do
		local part, at = workspace:FindPartOnRayWithIgnoreList(Ray.new(root.Position, Vector3.new(0, -300, 0)), ignored)
		if not part then return nil end
		if part.CanCollide then return at.Y end
		ignored[#ignored + 1] = part
	end
	return nil
end
local player = game:GetService("Players").LocalPlayer
local ready = game:GetService("ReplicatedStorage"):WaitForChild("JARFloorReady")
while true do
	wait(0.1)
	local character = player.Character
	local floor = character and character:FindFirstChild("JARFloor")
	local root = character and (character:FindFirstChild("HumanoidRootPart") or character:FindFirstChild("Torso"))
	if floor and root then
		local y = floorBelow(root, character)
		if y and y > floor.Value - 3 then ready:FireServer(character, y) end
	end
end
]]
	local sp = game:GetService("StarterPlayer")
	local sps = sp:FindFirstChild("StarterPlayerScripts")
	if not sps then sps = Instance.new("StarterPlayerScripts"); sps.Parent = sp end
	client.Parent = sps
	print "[JAR] characters wait for the ground when they spawn"
end)

-- Seal: protect JAR's remotes now that all of them exist
sealProtectRemotes()

game:GetService("RunService"):Run()`
)
