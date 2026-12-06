#!/bin/sh
# Stampa le note di rilascio di una versione prese da CHANGELOG.md: le righe
# tra "## [VERSIONE]" e il titolo di versione successivo (o i link in fondo).
# Esce con errore se la versione non c'è o se la sua sezione è vuota.
#
# Uso: release-notes.sh VERSIONE [CHANGELOG]
set -eu
version="$1"
file="${2:-CHANGELOG.md}"
notes=$(awk -v v="$version" '
	index($0, "## [" v "]") == 1 { found = 1; next }
	found && (/^## \[/ || /^\[[^]]+\]: /) { exit }
	found { print }
' "$file" | sed -e '/./,$!d')
if [ -z "$(printf '%s' "$notes" | tr -d '[:space:]')" ]; then
	echo "release-notes: nessuna sezione \"## [$version]\" in $file" >&2
	exit 1
fi
printf '%s\n' "$notes"
