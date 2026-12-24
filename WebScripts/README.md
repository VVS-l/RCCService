# WebScripts

Lets players in a browser run game scripts, on the same 2016 game servers as everyone else.

The 2016 game server compiles each script to its own kind of bytecode for its players. The browser player runs Luau and has no compiler, so without this it draws the game but runs no scripts: no camera, no walking, no menus. `JARWeb.dll` compiles the same scripts with the open-source [Luau](https://github.com/luau-lang/luau) compiler and sends those to browser players instead. PC players get exactly what they got before.

- `webscripts.cpp` becomes `JARWeb.dll`. A player counts as a browser player if they give their platform as "Web" when they join.
- `patch.py` makes the copy of `RCCService.exe` that loads the DLL. It changes the addresses of two calls and adds a small section. It only takes the build that JAR hosts games with (0.271.1.32426 with JAR's join key), with or without R15's changes, and keeps those. It can also take its own changes out again.

## Building

On Linux, with `g++-mingw-w64-i686-posix`:

```sh
./build.sh                                              # makes build/JARWeb.dll
python3 patch.py path/to/RCCService.exe RCCService.new  # makes the server that loads it
```

## Installing

In the folder of the server that hosts games (`RCC_HOST_EXE`):

1. Keep a copy of `RCCService.exe`.
2. Put `JARWeb.dll` beside it, and the patched server in its place.

Servers that start after that use it. If only the DLL is missing, servers still run and PC players notice nothing.

To undo it, put the copy back, or make it again with `python3 patch.py --undo RCCService.exe RCCService.old`. Both give back the exact program from before, R15 included.

R15's own undo puts back the program from before R15, so it takes this out too. Install this again after it.

Set `JAR_WEB_LOG` to a file name to log who joins from where, and each script sent to a browser.

## What doesn't work

- Scripts the server only has as bytecode can't be compiled again. Those from place files always have their source.
- The browser player's engine is newer than 2016 in places. `adapt` in `webscripts.cpp` covers the two differences found so far, a script asking for "Lua 5.1" and an object named `Enabled` inside a script.
