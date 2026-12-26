package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/minio/minio-go/v7"
)

func TestConfig(t *testing.T) {
	for _, c := range []Config{{}, {Endpoint: "localhost:9000", Bucket: "b", AccessKey: "a", SecretKey: "s"}, {Endpoint: "ftp://x", Bucket: "b", AccessKey: "a", SecretKey: "s"}, {Endpoint: "http://x", AccessKey: "a", SecretKey: "s"}} {
		if _, err := New(c); err == nil {
			t.Errorf("%+v passed", c)
		}
	}
}

// THINKIT_TEST_S3=http://127.0.0.1:24002, the RustFS of "make dienste".
func TestStore(t *testing.T) {
	addr := os.Getenv("THINKIT_TEST_S3")
	if addr == "" {
		t.Skip("needs RustFS")
	}
	ctx := context.Background()
	cfg := Config{Endpoint: addr, Bucket: "thinkit-test", AccessKey: "rustfsadmin", SecretKey: "rustfsadmin"}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.c.MakeBucket(ctx, cfg.Bucket, minio.MakeBucketOptions{}); err != nil && s.Check(ctx) != nil {
		t.Fatal(err)
	}
	want := bytes.Repeat([]byte("Größe\x00"), 1000)
	for i := range 5 {
		if err := s.Put(ctx, fmt.Sprintf("t/%d/ä b.bin", i), want); err != nil {
			t.Fatal(err)
		}
	}
	list, more, err := s.List(ctx, "t/", 3)
	if err != nil || len(list) != 3 || !more || list[0].Key != "t/0/ä b.bin" || list[0].Size != int64(len(want)) || list[0].Modified.IsZero() {
		t.Errorf("%+v, %v, %v", list, more, err)
	}
	if list, more, err = s.List(ctx, "t/", 5); err != nil || len(list) != 5 || more {
		t.Errorf("all: %d, %v, %v", len(list), more, err)
	}
	if b, err := s.Get(ctx, "t/0/ä b.bin", 1<<20); err != nil || !bytes.Equal(b, want) {
		t.Errorf("%d bytes, %v", len(b), err)
	}
	if _, err := s.Get(ctx, "t/0/ä b.bin", 10); err == nil || !strings.Contains(err.Error(), "more than 10") {
		t.Errorf("too large: %v", err)
	}
	for i := range 5 {
		for range 2 { // the second time it is gone
			if err := s.Delete(ctx, fmt.Sprintf("t/%d/ä b.bin", i)); err != nil {
				t.Error(err)
			}
		}
	}
	if _, err := s.Get(ctx, "t/0/ä b.bin", 10); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("gone: %v", err)
	}
	cfg.SecretKey = "wrong-wrong"
	bad, _ := New(cfg)
	if err := bad.Check(ctx); err == nil {
		t.Error("a wrong key passed")
	}
	if _, err := bad.Get(ctx, "x", 10); err == nil || !strings.Contains(err.Error(), "refuses") {
		t.Errorf("a wrong key: %v", err)
	}
	cfg.SecretKey, cfg.Bucket = "rustfsadmin", "thinkit-none"
	none, _ := New(cfg)
	if err := none.Check(ctx); err == nil || !strings.Contains(err.Error(), "no bucket") {
		t.Errorf("no bucket: %v", err)
	}
	if _, _, err := none.List(ctx, "", 10); err == nil || strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("no bucket: %v", err)
	}
}
