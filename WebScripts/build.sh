#!/bin/bash
# Builds JARWeb.dll here, on Linux. Needs g++-mingw-w64-i686-posix and curl
set -euo pipefail
cd "$(dirname "$0")"

# The browser player reads bytecode versions 3 to 14, but not what the newest compilers add to it. 0.720 is known to work
version=0.720
sha256=44607153273aa3e013587acba28d354cd678d8e8ecaac82c6b175348a33f17e7
luau=build/luau-$version
cxx=i686-w64-mingw32-g++-posix

mkdir -p build
if [ ! -d "$luau" ]; then
	curl -fsSL -o build/luau.tar.gz "https://codeload.github.com/luau-lang/luau/tar.gz/refs/tags/$version"
	echo "$sha256  build/luau.tar.gz" | sha256sum -c -
	tar xzf build/luau.tar.gz -C build
fi

includes=()
for part in Ast Bytecode Common Compiler; do includes+=("-I$luau/$part/include"); done
printf '%s\n' webscripts.cpp "$luau"/{Ast,Bytecode,Common,Compiler}/src/*.cpp |
	xargs -P "$(nproc)" -I{} bash -c '"$0" -std=c++17 -O2 -c "$1" -o "build/$(basename "$1").o" "${@:2}"' "$cxx" {} "${includes[@]}"
"$cxx" -shared -static -s -Wl,--kill-at,--no-insert-timestamp -o build/JARWeb.dll build/*.cpp.o
sha256sum build/JARWeb.dll
