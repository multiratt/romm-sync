package syncer

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHashCacheAndCombinedMD5CRC32(t *testing.T) {
	ResetHashCache()
	tmp := t.TempDir()
	p := filepath.Join(tmp, "sample.bin")
	if err := os.WriteFile(p, []byte("hello romm-sync"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	md5a, crca, err := HashFileMD5AndCRC32(p)
	if err != nil {
		t.Fatalf("HashFileMD5AndCRC32: %v", err)
	}
	if len(md5a) != 32 || len(crca) != 8 {
		t.Fatalf("unexpected hash lengths md5=%q crc=%q", md5a, crca)
	}

	// Cache hit should match single-hash helpers.
	md5b, err := MD5File(p)
	if err != nil || md5b != md5a {
		t.Fatalf("MD5File mismatch: %q vs %q err=%v", md5b, md5a, err)
	}
	crcb, err := CRC32File(p)
	if err != nil || crcb != crca {
		t.Fatalf("CRC32File mismatch: %q vs %q err=%v", crcb, crca, err)
	}

	// Modify file content + mtime -> cache must invalidate.
	if err := os.WriteFile(p, []byte("hello romm-sync v2!"), 0o644); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(p, future, future)
	md5c, crcc, err := HashFileMD5AndCRC32(p)
	if err != nil {
		t.Fatalf("HashFileMD5AndCRC32 after edit: %v", err)
	}
	if md5c == md5a || crcc == crca {
		t.Fatalf("expected cache invalidation after rewrite")
	}
	ResetHashCache()
}
