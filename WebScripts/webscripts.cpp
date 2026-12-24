// Sends browser players their scripts as Luau bytecode. See README.md.
//
// The 2016 game server (RCCService 0.271.1.32426) compiles every script to encrypted Lua 5.1 bytecode for its players. The browser player runs Luau instead, and was built without a compiler, so it can run none of them. The two functions exported here stand in for one call each in the server (see patch.py):
// - jarTicket, as a player joins, notes which players are in a browser.
// - jarScript, as a script is sent, swaps the bytecode for Luau's if it is going to one of them.
// Everyone else gets what the server made, untouched.

#include <windows.h>

#include <cstdarg>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <mutex>
#include <string>
#include <unordered_map>
#include <unordered_set>

#include "luacode.h"

namespace {

// std::string in the server, which was built with Visual C++ 2012
struct ServerString {
	union {
		const char* pointer;
		char local[16];
	};
	uint32_t size;
	uint32_t capacity;

	std::string copy() const { return std::string(capacity >= 16 ? pointer : local, size); }
};
static_assert(sizeof(ServerString) == 24, "The server is 32-bit");

// A script the server has compiled. It keeps a list of them, and refers to each by its place in it
struct Script {
	ServerString source;
	ServerString bytecode[2];
};

// boost::optional<std::string> in the server
struct OptionalString {
	bool filled;
	ServerString value;
};

// Where things are in the server, from its usual base address of 0x400000
constexpr uintptr_t usualBase = 0x400000;
constexpr uintptr_t getScriptAddress = 0xc76e10;
constexpr uintptr_t readStringAddress = 0xcd77a0;
constexpr uintptr_t assignStringAddress = 0x404fd0;
constexpr size_t serverScripts = 0xadc;
// Local variables of ServerReplicator::processTicket
constexpr size_t ticketPlatform = 0x9c;

// What the browser player gives as its platform. The PC client gives "Win32"
const char webPlatform[] = "Web";

using AssignString = void(__thiscall*)(ServerString*, const ServerString*, uint32_t from, uint32_t count);
AssignString assignString;

std::mutex mutex;
std::unordered_set<const char*> webPlayers;
// Luau bytecode by source, so each script is only compiled once
std::unordered_map<std::string, std::string> compiled;
FILE* logFile;

void log(const char* format, ...) {
	if (!logFile) return;
	va_list args;
	va_start(args, format);
	vfprintf(logFile, format, args);
	va_end(args);
	fputc('\n', logFile);
	fflush(logFile);
}

// The browser player's engine is newer than 2016 in two ways that old scripts can trip over. Neither change adds or removes a line, so errors still name the right one
std::string adapt(std::string source) {
	// It gives its version as "Luau", and some scripts refuse to run on anything but "Lua 5.1"
	if (source.find("_VERSION") != std::string::npos) source.insert(0, "local _VERSION = 'Lua 5.1' ");

	// Its scripts have an Enabled property, which hides an object of that name inside the script. The property has no Value, so this can only have meant the object
	const std::string from = "script.Enabled.Value";
	const std::string to = "script:FindFirstChild('Enabled').Value";
	for (size_t at = 0; (at = source.find(from, at)) != std::string::npos; at += to.size())
		source.replace(at, from.size(), to);
	return source;
}

const std::string& compile(const std::string& source) {
	const auto found = compiled.find(source);
	if (found != compiled.end()) return found->second;

	const std::string adapted = adapt(source);
	lua_CompileOptions options = {};
	options.optimizationLevel = 1;
	options.debugLevel = 1;
	size_t size = 0;
	char* const bytecode = luau_compile(adapted.data(), adapted.size(), &options, &size);
	if (!bytecode) throw std::bad_alloc();
	std::string result(bytecode, size);
	free(bytecode);

	// Bytecode that starts with 0 is an error message instead. It is still sent, as the player then shows the error in its console
	if (result[0] == 0) log("Script doesn't compile: %s", result.c_str() + 1);
	return compiled.emplace(source, std::move(result)).first->second;
}

}  // namespace

extern "C" {

uintptr_t jarGetScript;
uintptr_t jarReadString;

void __cdecl jarSwapScript(const char* replicator, const char* server, OptionalString* sent, int index) {
	if (!sent->filled) return;
	try {
		const std::lock_guard<std::mutex> guard(mutex);
		if (!webPlayers.count(replicator)) return;

		const Script* const scripts = *reinterpret_cast<Script* const*>(server + serverScripts);
		const std::string source = scripts[index].source.copy();
		// Scripts that came without their source can't be compiled again
		if (source.empty()) return;
		const std::string& bytecode = compile(source);

		ServerString view;
		view.pointer = bytecode.data();
		view.size = bytecode.size();
		view.capacity = bytecode.size() < 16 ? 16 : bytecode.size();
		assignString(&sent->value, &view, 0, UINT32_MAX);
		log("Sent script %d: %u bytes of source, %u of bytecode", index, unsigned(source.size()), unsigned(bytecode.size()));
	} catch (const std::exception& e) {
		// The player gets the server's own bytecode, which it reports as an error for this one script
		log("Couldn't swap script %d: %s", index, e.what());
	}
}

void __cdecl jarNotePlayer(const char* replicator, const char* frame) {
	try {
		const std::string platform = reinterpret_cast<const ServerString*>(frame - ticketPlatform)->copy();
		log("A player joined from %s", platform.c_str());
		const std::lock_guard<std::mutex> guard(mutex);
		// A replicator's address may have belonged to someone who has left, so everyone is noted
		if (platform == webPlatform)
			webPlayers.insert(replicator);
		else
			webPlayers.erase(replicator);
	} catch (const std::exception& e) {
		log("Couldn't note a player: %s", e.what());
	}
}

// Replaces the call to Server::getScript(OptionalString* result, int index, bool variant) in ServerReplicator's encodeProtectedString. ecx is the Server, and esi is the ServerReplicator
__attribute__((naked, dllexport)) void jarScript() {
	__asm__(
		"pushl %ebp\n"
		"movl %esp, %ebp\n"
		"pushl %ecx\n"
		"pushl 16(%ebp)\n"
		"pushl 12(%ebp)\n"
		"pushl 8(%ebp)\n"
		"call *_jarGetScript\n"
		"pushl 12(%ebp)\n"
		"pushl 8(%ebp)\n"
		"pushl -4(%ebp)\n"
		"pushl %esi\n"
		"call _jarSwapScript\n"
		"movl 8(%ebp), %eax\n"
		"leave\n"
		"ret $12\n");
}

// Replaces the call to readString(std::string* out, BitStream* in) that follows the platform's in ServerReplicator::processTicket. edi is the ServerReplicator, and ebp is still processTicket's frame
__attribute__((naked, dllexport)) void jarTicket() {
	__asm__(
		"pushl 8(%esp)\n"
		"pushl 8(%esp)\n"
		"call *_jarReadString\n"
		"addl $8, %esp\n"
		"pushl %eax\n"
		"pushl %ebp\n"
		"pushl %edi\n"
		"call _jarNotePlayer\n"
		"addl $8, %esp\n"
		"popl %eax\n"
		"ret\n");
}

}  // extern "C"

BOOL WINAPI DllMain(HINSTANCE, DWORD reason, void*) {
	if (reason == DLL_PROCESS_ATTACH) {
		const uintptr_t moved = reinterpret_cast<uintptr_t>(GetModuleHandleA(nullptr)) - usualBase;
		jarGetScript = moved + getScriptAddress;
		jarReadString = moved + readStringAddress;
		assignString = reinterpret_cast<AssignString>(moved + assignStringAddress);
		if (const char* const path = getenv("JAR_WEB_LOG")) logFile = fopen(path, "a");
	}
	return TRUE;
}
