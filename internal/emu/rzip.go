package emu

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/klauspost/compress/zstd"
)

const (
	RZIPVersionDeflate byte = 1
	RZIPVersionZstd    byte = 2

	rzipHeaderSize   = 20
	rzipMaxChunkSize = 64 * 1024 * 1024
)

var rzipMagicPrefix = [6]byte{'#', 'R', 'Z', 'I', 'P', 'v'}

// DetectRZIPVersion checks whether the file at path starts with RetroArch's
// "#RZIPv<ver>#" header (ver 1 = zlib/deflate, ver 2 = zstd).
func DetectRZIPVersion(path string) (byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	var hdr [8]byte
	n, err := io.ReadFull(f, hdr[:])
	if err != nil || n < 8 {
		return 0, false
	}
	if !bytes.Equal(hdr[:6], rzipMagicPrefix[:]) || hdr[7] != '#' {
		return 0, false
	}
	if hdr[6] != RZIPVersionDeflate && hdr[6] != RZIPVersionZstd {
		return 0, false
	}
	return hdr[6], true
}

// DecompressRZIP decodes a RetroArch RZIP stream (v1 deflate/zlib or v2 zstd)
// matching libretro-common/streams/rzip_stream.c.
func DecompressRZIP(r io.Reader, w io.Writer) (byte, int64, error) {
	var hdr [rzipHeaderSize]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, 0, fmt.Errorf("read rzip header: %w", err)
	}
	if !bytes.Equal(hdr[:6], rzipMagicPrefix[:]) || hdr[7] != '#' {
		return 0, 0, errors.New("not an RZIP stream")
	}
	ver := hdr[6]
	if ver != RZIPVersionDeflate && ver != RZIPVersionZstd {
		return ver, 0, fmt.Errorf("unsupported RZIP version %d", ver)
	}
	chunkSize := binary.LittleEndian.Uint32(hdr[8:12])
	if chunkSize == 0 || chunkSize > rzipMaxChunkSize {
		return ver, 0, fmt.Errorf("invalid RZIP chunk size %d", chunkSize)
	}
	totalSize := binary.LittleEndian.Uint64(hdr[12:20])
	if totalSize == 0 {
		return ver, 0, nil
	}

	var zdec *zstd.Decoder
	if ver == RZIPVersionZstd {
		var err error
		zdec, err = zstd.NewReader(nil)
		if err != nil {
			return ver, 0, fmt.Errorf("init zstd decoder: %w", err)
		}
		defer zdec.Close()
	}

	var written int64
	var compLenBuf [4]byte
	var compBuf []byte
	var outBuf []byte
	maxComp := uint64(chunkSize) * 2

	for uint64(written) < totalSize {
		if _, err := io.ReadFull(r, compLenBuf[:]); err != nil {
			return ver, written, fmt.Errorf("read rzip chunk length: %w", err)
		}
		compSize := binary.LittleEndian.Uint32(compLenBuf[:])
		if compSize == 0 || uint64(compSize) > maxComp {
			return ver, written, fmt.Errorf("invalid RZIP compressed chunk size %d", compSize)
		}
		if cap(compBuf) < int(compSize) {
			compBuf = make([]byte, compSize)
		} else {
			compBuf = compBuf[:compSize]
		}
		if _, err := io.ReadFull(r, compBuf); err != nil {
			return ver, written, fmt.Errorf("read rzip chunk payload: %w", err)
		}

		var decoded []byte
		var err error
		switch ver {
		case RZIPVersionZstd:
			outBuf = outBuf[:0]
			decoded, err = zdec.DecodeAll(compBuf, outBuf)
			if err != nil {
				return ver, written, fmt.Errorf("zstd decode rzip chunk: %w", err)
			}
			outBuf = decoded
		case RZIPVersionDeflate:
			zr, zErr := zlib.NewReader(bytes.NewReader(compBuf))
			if zErr != nil {
				return ver, written, fmt.Errorf("zlib open rzip chunk: %w", zErr)
			}
			decoded, err = io.ReadAll(io.LimitReader(zr, int64(chunkSize)+1))
			_ = zr.Close()
			if err != nil {
				return ver, written, fmt.Errorf("zlib decode rzip chunk: %w", err)
			}
		}

		if uint64(len(decoded)) > uint64(chunkSize) {
			return ver, written, fmt.Errorf("rzip chunk exceeds declared chunk size (%d > %d)", len(decoded), chunkSize)
		}
		n, wErr := w.Write(decoded)
		written += int64(n)
		if wErr != nil {
			return ver, written, fmt.Errorf("write decompressed rzip chunk: %w", wErr)
		}
		if uint64(written) > totalSize {
			return ver, written, fmt.Errorf("rzip output exceeds declared total size (%d > %d)", written, totalSize)
		}
	}
	return ver, written, nil
}

// DecompressRZIPFile atomically decompresses srcPath into dstPath when srcPath is a
// RetroArch RZIP container (v1 or v2). If srcPath is not RZIP, it returns wasRZIP=false
// without creating dstPath.
func DecompressRZIPFile(srcPath, dstPath string) (wasRZIP bool, version byte, written int64, err error) {
	ver, ok := DetectRZIPVersion(srcPath)
	if !ok {
		return false, 0, 0, nil
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return true, ver, 0, err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return true, ver, 0, err
	}
	tmpPath := dstPath + ".rzip.tmp"
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return true, ver, 0, err
	}
	decVer, n, decErr := DecompressRZIP(in, out)
	if decErr != nil {
		_ = out.Close()
		_ = os.Remove(tmpPath)
		return true, decVer, n, decErr
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return true, decVer, n, err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return true, decVer, n, err
	}
	return true, decVer, n, nil
}
