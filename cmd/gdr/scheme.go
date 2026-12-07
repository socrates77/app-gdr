package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Registrazione dello schema gdr://: il sistema apre i link d'invito con
// questo eseguibile, passando il link come unico argomento. Le funzioni che
// compongono i comandi sono pure, così si provano su ogni sistema.

const (
	desktopFileName = "gdr-link.desktop"
	schemeMime      = "x-scheme-handler/gdr"
	windowsKey      = `HKCU\Software\Classes\gdr`
)

// executablePath è il percorso assoluto di questo eseguibile, senza link
// simbolici.
func executablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("percorso dell'eseguibile: %w", err)
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return filepath.Abs(exe)
}

// windowsOpenCommand è il comando che Windows esegue per un link gdr://.
func windowsOpenCommand(exe string) string {
	return `"` + exe + `" "%1"`
}

// windowsRegCommands sono i comandi reg.exe che registrano lo schema per
// l'utente corrente (niente permessi di amministratore).
func windowsRegCommands(exe string) [][]string {
	return [][]string{
		{"add", windowsKey, "/ve", "/d", "URL:gdr", "/f"},
		{"add", windowsKey, "/v", "URL Protocol", "/d", "", "/f"},
		{"add", windowsKey + `\shell\open\command`, "/ve", "/d", windowsOpenCommand(exe), "/f"},
	}
}

// desktopExecQuote mette exe tra virgolette secondo la specifica Desktop
// Entry: dentro le virgolette vanno protetti " ` $ e \, e % va raddoppiato
// (introduce i codici come %u).
func desktopExecQuote(exe string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`, `%`, `%%`)
	q := `"` + r.Replace(exe) + `"`
	// Nei file .desktop anche la barra rovescia della stringa va raddoppiata.
	return strings.ReplaceAll(q, `\`, `\\`)
}

// desktopEntry è il file .desktop che associa lo schema all'eseguibile su
// Linux. NoDisplay: non compare nel menu delle applicazioni.
func desktopEntry(exe string) string {
	return "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=GdR\n" +
		"Comment=Apre gli inviti alle partite (link gdr://)\n" +
		"Exec=" + desktopExecQuote(exe) + " %u\n" +
		"Terminal=false\n" +
		"NoDisplay=true\n" +
		"MimeType=" + schemeMime + ";\n"
}

// applicationsDir è la cartella dei file .desktop dell'utente.
func applicationsDir() (string, error) {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "applications"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cartella utente: %w", err)
	}
	return filepath.Join(home, ".local", "share", "applications"), nil
}
