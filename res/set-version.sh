#!/usr/bin/env bash
# Stamps a version into the Windows resources and rebuilds rsrc_windows_amd64.syso.
#   bash res/set-version.sh 2.1.0
# Needs windres (Ubuntu: apt-get install binutils-mingw-w64-x86-64) and cpp.
set -euo pipefail
V="${1#v}"
[[ "$V" =~ ^[0-9]+(\.[0-9]+){0,2}$ ]] || { echo "usage: $0 2.1.0" >&2; exit 2; }
IFS=. read -r A B C _ <<< "$V.0.0"
cd "$(dirname "$0")"
sed -i -E "s/^(FILEVERSION|PRODUCTVERSION) .*/\1 $A,$B,$C,0/" app.rc
sed -i -E "s/(VALUE \"(File|Product)Version\", )\"[^\"]*\"/\1\"$V\"/" app.rc
sed -i -E "s/(<assemblyIdentity version=)\"[^\"]*\"/\1\"$A.$B.$C.0\"/" app.manifest
args=(-O coff -F pe-x86-64 -i app.rc -o ../rsrc_windows_amd64.syso)
if [[ -n "${MOGGER_WINDOWS_WINDRES:-}" ]]; then
  # Git Bash on Windows. app.rc is self-contained and needs no C preprocessor.
  "$MOGGER_WINDOWS_WINDRES" --preprocessor=more.com "${args[@]}"
else
  x86_64-w64-mingw32-windres --preprocessor=cpp --preprocessor-arg=-P "${args[@]}"
fi
echo "Windows resources now say $V"
