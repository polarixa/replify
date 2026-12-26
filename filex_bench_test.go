package replify

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/polarixa/replify/pkg/sysx"
)

var (
	benchFSBool  bool
	benchFSBytes []byte
	benchFSName  string
	benchFSReply *wrapper
)

func benchFile(b *testing.B, size int) string {
	b.Helper()
	path := filepath.Join(b.TempDir(), "f")
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), size), 0o600); err != nil {
		b.Fatal(err)
	}
	return path
}

func BenchmarkFS_FileExists(b *testing.B) {
	path := benchFile(b, 1)
	b.Run("direct", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchFSBool = sysx.FileExists(path)
		}
	})
	b.Run("wrapped", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchFSBool, benchFSReply = FS.FileExists(path)
		}
	})
}

func BenchmarkFS_ReadBytes(b *testing.B) {
	for name, size := range map[string]int{"small": 64, "large": 8 << 20} {
		path := benchFile(b, size)
		b.Run(name+"/direct", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				benchFSBytes, _ = sysx.ReadBytes(path)
			}
		})
		b.Run(name+"/wrapped", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				benchFSBytes, benchFSReply = FS.ReadBytes(path)
			}
		})
	}
}

func BenchmarkFS_BaseName(b *testing.B) {
	b.Run("direct", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchFSName = sysx.BaseName("/var/log/app.log")
		}
	})
	b.Run("wrapped", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchFSName, benchFSReply = FS.BaseName("/var/log/app.log")
		}
	})
}

func BenchmarkFS_Failure(b *testing.B) {
	path := filepath.Join(b.TempDir(), "missing")
	b.ReportAllocs()
	for b.Loop() {
		benchFSBytes, benchFSReply = FS.ReadBytes(path)
	}
}
