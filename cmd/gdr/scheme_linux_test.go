package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRegisterSchemeLinux(t *testing.T) {
	if _, err := exec.LookPath("xdg-mime"); err != nil {
		t.Skip("xdg-mime non disponibile")
	}
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // xdg-mime scrive qui mimeapps.list
	if err := registerScheme("/opt/gdr/gdr"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(data, "applications", desktopFileName)
	if b, err := os.ReadFile(path); err != nil || string(b) != desktopEntry("/opt/gdr/gdr") {
		t.Fatalf("file .desktop: %v\n%s", err, b)
	}
	if err := unregisterScheme(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file .desktop ancora presente: %v", err)
	}
}
