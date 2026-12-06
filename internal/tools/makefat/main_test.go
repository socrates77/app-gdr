package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"errors"
	"path/filepath"
	"testing"
)

// thinMachO costruisce un Mach-O a 64 bit minimo (solo intestazione, nessun
// comando) per l'architettura data, seguito da payload.
func thinMachO(cpu macho.Cpu, sub uint32, payload string) []byte {
	var b []byte
	le := binary.LittleEndian
	b = le.AppendUint32(b, macho.Magic64)
	b = le.AppendUint32(b, uint32(cpu))
	b = le.AppendUint32(b, sub)
	b = le.AppendUint32(b, uint32(macho.TypeExec))
	b = le.AppendUint32(b, 0) // ncmds
	b = le.AppendUint32(b, 0) // sizeofcmds
	b = le.AppendUint32(b, 0) // flags
	b = le.AppendUint32(b, 0) // riservato
	return append(b, payload...)
}

func TestWriteFat(t *testing.T) {
	arm := thinMachO(macho.CpuArm64, 0, "parte arm64")
	amd := thinMachO(macho.CpuAmd64, 3, "parte x86-64, un po' più lunga")
	var buf bytes.Buffer
	if err := writeFat(&buf, [][]byte{arm, amd}); err != nil {
		t.Fatal(err)
	}
	ff, err := macho.NewFatFile(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("il risultato non è un file universale: %v", err)
	}
	if len(ff.Arches) != 2 {
		t.Fatalf("architetture = %d", len(ff.Arches))
	}
	for i, want := range []struct {
		cpu  macho.Cpu
		sub  uint32
		data []byte
	}{{macho.CpuArm64, 0, arm}, {macho.CpuAmd64, 3, amd}} {
		// arm64 allineato a 16 KiB, x86-64 a 4 KiB, come fa lipo.
		a := ff.Arches[i]
		if al := alignFor(want.cpu); a.Cpu != want.cpu || a.SubCpu != want.sub || a.Align != al || a.Offset%(1<<al) != 0 {
			t.Errorf("voce %d = %+v", i, a.FatArchHeader)
		}
		if got := buf.Bytes()[a.Offset : a.Offset+a.Size]; !bytes.Equal(got, want.data) {
			t.Errorf("parte %d alterata", i)
		}
	}
}

func TestWriteFatErrors(t *testing.T) {
	arm := thinMachO(macho.CpuArm64, 0, "")
	var buf bytes.Buffer
	if err := writeFat(&buf, [][]byte{arm, arm}); !errors.Is(err, errDuplicateArch) {
		t.Errorf("architettura ripetuta: %v", err)
	}
	if err := writeFat(&buf, [][]byte{arm, []byte("MZ non è Mach-O")}); err == nil {
		t.Error("nessun errore su un file non Mach-O")
	}
}

func TestRun(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "universale")
	if err := run(out, []string{filepath.Join(dir, "manca")}); err == nil {
		t.Error("nessun errore su un file mancante")
	}
}
