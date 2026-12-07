package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestWindowsRegCommands(t *testing.T) {
	exe := `C:\Program Files\GdR\gdr.exe`
	got := windowsRegCommands(exe)
	want := [][]string{
		{"add", `HKCU\Software\Classes\gdr`, "/ve", "/d", "URL:gdr", "/f"},
		{"add", `HKCU\Software\Classes\gdr`, "/v", "URL Protocol", "/d", "", "/f"},
		{"add", `HKCU\Software\Classes\gdr\shell\open\command`, "/ve", "/d", `"C:\Program Files\GdR\gdr.exe" "%1"`, "/f"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("comandi = %q", got)
	}
}

func TestDesktopExecQuote(t *testing.T) {
	tests := []struct{ exe, want string }{
		{"/usr/local/bin/gdr", `"/usr/local/bin/gdr"`},
		{"/home/a b/gdr", `"/home/a b/gdr"`},
		{`/home/x"y/gdr`, `"/home/x\\"y/gdr"`},
		{"/home/$HOME/gdr", `"/home/\\$HOME/gdr"`},
		{"/home/a`b/gdr", "\"/home/a\\\\`b/gdr\""},
		{`/home/a\b/gdr`, `"/home/a\\\\b/gdr"`},
		{"/home/100%/gdr", `"/home/100%%/gdr"`},
	}
	for _, tt := range tests {
		if got := desktopExecQuote(tt.exe); got != tt.want {
			t.Errorf("desktopExecQuote(%q) = %s, atteso %s", tt.exe, got, tt.want)
		}
	}
}

func TestDesktopEntry(t *testing.T) {
	e := desktopEntry("/opt/gdr/gdr")
	for _, line := range []string{
		"[Desktop Entry]\n",
		"Exec=\"/opt/gdr/gdr\" %u\n",
		"MimeType=x-scheme-handler/gdr;\n",
		"NoDisplay=true\n",
	} {
		if !strings.Contains(e, line) {
			t.Errorf("manca %q in:\n%s", line, e)
		}
	}
}
