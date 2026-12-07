//go:build !windows && !linux

package main

import "errors"

// Su macOS il link arriva come evento Cocoa e serve un pacchetto .app:
// rimandato alla Fase 4 (vedi docs/ARCHITECTURE.md).
var errSchemeUnsupported = errors.New(`registrazione dei link gdr:// non ancora disponibile su questo sistema: apri l'invito da terminale con gdr "gdr://…"`)

func registerScheme(string) error { return errSchemeUnsupported }

func unregisterScheme() error { return errSchemeUnsupported }
