package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func registerScheme(exe string) error {
	dir, err := applicationsDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cartella delle applicazioni: %w", err)
	}
	path := filepath.Join(dir, desktopFileName)
	if err := os.WriteFile(path, []byte(desktopEntry(exe)), 0o644); err != nil {
		return fmt.Errorf("file %s: %w", path, err)
	}
	// update-desktop-database è facoltativo; xdg-mime rende gdr il
	// gestore predefinito dei link gdr://.
	_ = runTool("update-desktop-database", dir)
	if err := runTool("xdg-mime", "default", desktopFileName, schemeMime); err != nil {
		return fmt.Errorf("xdg-mime: %w (il file %s è stato scritto)", err, path)
	}
	return nil
}

func unregisterScheme() error {
	dir, err := applicationsDir()
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, desktopFileName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("rimozione: %w", err)
	}
	_ = runTool("update-desktop-database", dir)
	return nil
}

func runTool(name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, out)
	}
	return nil
}
