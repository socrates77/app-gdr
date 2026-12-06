// Comando makefat unisce più eseguibili Mach-O (macOS), uno per architettura,
// in un unico eseguibile "universale", come fa lipo -create. Serve a
// costruire la versione per Mac su sistemi che non hanno lipo (Linux).
//
//	go run ./internal/tools/makefat -o gdr gdr-arm64 gdr-amd64
package main

import (
	"debug/macho"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

// alignFor è l'allineamento (log2) di una parte nel file universale, come lo
// sceglie lipo: 16 KiB (la pagina di arm64) per arm64, 4 KiB per le altre.
func alignFor(cpu macho.Cpu) uint32 {
	if cpu == macho.CpuArm64 {
		return 14
	}
	return 12
}

func main() {
	out := flag.String("o", "", "file universale da creare")
	flag.Parse()
	if *out == "" || flag.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "uso: makefat -o universale eseguibile1 eseguibile2 ...")
		os.Exit(2)
	}
	if err := run(*out, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "makefat:", err)
		os.Exit(1)
	}
}

func run(out string, inputs []string) error {
	parts := make([][]byte, len(inputs))
	for i, in := range inputs {
		b, err := os.ReadFile(in)
		if err != nil {
			return fmt.Errorf("lettura: %w", err)
		}
		parts[i] = b
	}
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("creazione: %w", err)
	}
	if err := writeFat(f, parts); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// errDuplicateArch indica due eseguibili per la stessa architettura.
var errDuplicateArch = errors.New("architettura ripetuta")

// writeFat scrive il file universale: intestazione, una voce per parte e le
// parti, ciascuna allineata secondo alignFor. I campi sono big-endian.
func writeFat(w io.Writer, parts [][]byte) error {
	type arch struct {
		cpu    macho.Cpu
		subCpu uint32
	}
	archs := make([]arch, len(parts))
	seen := make(map[macho.Cpu]bool)
	for i, p := range parts {
		m, err := macho.NewFile(readerAt(p))
		if err != nil {
			return fmt.Errorf("parte %d: non è un eseguibile Mach-O: %w", i+1, err)
		}
		if seen[m.Cpu] {
			return fmt.Errorf("parte %d (%v): %w", i+1, m.Cpu, errDuplicateArch)
		}
		seen[m.Cpu] = true
		archs[i] = arch{m.Cpu, m.SubCpu}
	}

	header := 8 + 20*len(parts)
	offset := header
	var hdr []byte
	hdr = binary.BigEndian.AppendUint32(hdr, macho.MagicFat)
	hdr = binary.BigEndian.AppendUint32(hdr, uint32(len(parts)))
	offsets := make([]int, len(parts))
	for i, p := range parts {
		align := alignFor(archs[i].cpu)
		offset = roundUp(offset, 1<<align)
		offsets[i] = offset
		hdr = binary.BigEndian.AppendUint32(hdr, uint32(archs[i].cpu))
		hdr = binary.BigEndian.AppendUint32(hdr, archs[i].subCpu)
		hdr = binary.BigEndian.AppendUint32(hdr, uint32(offset))
		hdr = binary.BigEndian.AppendUint32(hdr, uint32(len(p)))
		hdr = binary.BigEndian.AppendUint32(hdr, align)
		offset += len(p)
	}
	if offset > 1<<32-1 {
		return errors.New("file universale oltre 4 GiB")
	}
	if _, err := w.Write(hdr); err != nil {
		return fmt.Errorf("scrittura: %w", err)
	}
	pos := len(hdr)
	for i, p := range parts {
		if _, err := w.Write(make([]byte, offsets[i]-pos)); err != nil {
			return fmt.Errorf("scrittura: %w", err)
		}
		if _, err := w.Write(p); err != nil {
			return fmt.Errorf("scrittura: %w", err)
		}
		pos = offsets[i] + len(p)
	}
	return nil
}

func roundUp(n, align int) int { return (n + align - 1) / align * align }

type readerAt []byte

func (r readerAt) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(r)) {
		return 0, io.EOF
	}
	n := copy(p, r[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
