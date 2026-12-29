package emu

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func BuildTestRZIP(t *testing.T, ver byte, chunkSize int, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	var hdr [20]byte
	copy(hdr[:6], "#RZIPv")
	hdr[6] = ver
	hdr[7] = '#'
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(chunkSize))
	binary.LittleEndian.PutUint64(hdr[12:20], uint64(len(raw)))
	buf.Write(hdr[:])

	var enc *zstd.Encoder
	if ver == RZIPVersionZstd {
		var err error
		enc, err = zstd.NewWriter(nil)
		if err != nil {
			t.Fatal(err)
		}
		defer enc.Close()
	}

	for off := 0; off < len(raw); off += chunkSize {
		end := off + chunkSize
		if end > len(raw) {
			end = len(raw)
		}
		chunk := raw[off:end]
		var comp []byte
		switch ver {
		case RZIPVersionZstd:
			comp = enc.EncodeAll(chunk, nil)
		case RZIPVersionDeflate:
			var cb bytes.Buffer
			zw := zlib.NewWriter(&cb)
			if _, err := zw.Write(chunk); err != nil {
				t.Fatal(err)
			}
			if err := zw.Close(); err != nil {
				t.Fatal(err)
			}
			comp = cb.Bytes()
		default:
			t.Fatalf("unsupported test version %d", ver)
		}
		var lenBuf [4]byte
		binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(comp)))
		buf.Write(lenBuf[:])
		buf.Write(comp)
	}
	return buf.Bytes()
}

func TestRZIPDecompressMultiChunkZstdAndZlib(t *testing.T) {
	payload := append([]byte("RASTATE\x01"), bytes.Repeat([]byte("ABCDEF0123456789"), 2000)...)
	for _, ver := range []byte{RZIPVersionZstd, RZIPVersionDeflate} {
		archive := BuildTestRZIP(t, ver, 4096, payload)
		var out bytes.Buffer
		gotVer, written, err := DecompressRZIP(bytes.NewReader(archive), &out)
		if err != nil {
			t.Fatalf("ver=%d DecompressRZIP failed: %v", ver, err)
		}
		if gotVer != ver {
			t.Errorf("got version %d, want %d", gotVer, ver)
		}
		if written != int64(len(payload)) {
			t.Errorf("ver=%d written=%d, want %d", ver, written, len(payload))
		}
		if !bytes.Equal(out.Bytes(), payload) {
			t.Errorf("ver=%d payload mismatch", ver)
		}
	}
}

func TestRZIPFileEmptyAndPassthrough(t *testing.T) {
	tmp := t.TempDir()

	// Empty RZIP v2 file.
	emptyPath := filepath.Join(tmp, "empty.state")
	emptyDst := filepath.Join(tmp, "empty.out")
	if err := os.WriteFile(emptyPath, BuildTestRZIP(t, RZIPVersionZstd, 4096, nil), 0o644); err != nil {
		t.Fatal(err)
	}
	was, ver, n, err := DecompressRZIPFile(emptyPath, emptyDst)
	if err != nil || !was || ver != RZIPVersionZstd || n != 0 {
		t.Fatalf("empty RZIP: was=%v ver=%d n=%d err=%v", was, ver, n, err)
	}
	if b, err := os.ReadFile(emptyDst); err != nil || len(b) != 0 {
		t.Fatalf("expected empty output file, got len=%d err=%v", len(b), err)
	}

	// Non-RZIP passthrough.
	rawPath := filepath.Join(tmp, "raw.state")
	rawDst := filepath.Join(tmp, "raw.out")
	if err := os.WriteFile(rawPath, []byte("RASTATE\x01hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	was, _, _, err = DecompressRZIPFile(rawPath, rawDst)
	if err != nil || was {
		t.Fatalf("expected wasRZIP=false err=nil, got was=%v err=%v", was, err)
	}
	if _, err := os.Stat(rawDst); !os.IsNotExist(err) {
		t.Errorf("expected dst not to be created for non-RZIP input")
	}
}
