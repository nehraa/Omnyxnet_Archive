package compression_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/omnyxnet/comms/pkg/compression"
)

func TestZstdRoundtrip(t *testing.T) {
	data := []byte(strings.Repeat("hello omnyxnet ", 100))
	compressed, ratio, err := compression.Compress(data, compression.CodecZstd)
	if err != nil {
		t.Fatalf("Compress zstd: %v", err)
	}
	if ratio >= 1.0 {
		t.Logf("zstd ratio=%.3f (expected < 1.0 for repetitive data)", ratio)
	}

	decompressed, err := compression.Decompress(compressed, compression.CodecZstd)
	if err != nil {
		t.Fatalf("Decompress zstd: %v", err)
	}
	if !bytes.Equal(decompressed, data) {
		t.Fatalf("Roundtrip mismatch: got %d bytes, want %d", len(decompressed), len(data))
	}
}

func TestOpusFramingRoundtrip(t *testing.T) {
	// Simulate a 160-byte PCM frame (10ms at 16kHz).
	data := bytes.Repeat([]byte{0x12, 0x34}, 80)
	compressed, _, err := compression.Compress(data, compression.CodecOpus)
	if err != nil {
		t.Fatalf("Compress opus: %v", err)
	}
	decompressed, err := compression.Decompress(compressed, compression.CodecOpus)
	if err != nil {
		t.Fatalf("Decompress opus: %v", err)
	}
	if !bytes.Equal(decompressed, data) {
		t.Fatalf("Opus roundtrip mismatch")
	}
}

func TestH265FramingRoundtrip(t *testing.T) {
	data := bytes.Repeat([]byte{0xAB, 0xCD, 0xEF}, 256)
	compressed, _, err := compression.Compress(data, compression.CodecH265)
	if err != nil {
		t.Fatalf("Compress h265: %v", err)
	}
	decompressed, err := compression.Decompress(compressed, compression.CodecH265)
	if err != nil {
		t.Fatalf("Decompress h265: %v", err)
	}
	if !bytes.Equal(decompressed, data) {
		t.Fatalf("H265 roundtrip mismatch")
	}
}

func TestEmptyInputReturnsError(t *testing.T) {
	_, _, err := compression.Compress(nil, compression.CodecZstd)
	if err == nil {
		t.Fatal("Expected error for empty input, got nil")
	}
}

func TestTamperedFrameReturnsError(t *testing.T) {
	data := []byte("test data for zstd compression")
	compressed, _, err := compression.Compress(data, compression.CodecZstd)
	if err != nil {
		t.Fatalf("Compress: %v", err)
	}
	// Corrupt the payload (after the 5-byte header).
	if len(compressed) > 6 {
		compressed[6] ^= 0xFF
	}
	_, err = compression.Decompress(compressed, compression.CodecZstd)
	if err == nil {
		t.Fatal("Expected error for corrupted payload, got nil")
	}
}

func TestCodecStringRepresentation(t *testing.T) {
	cases := map[compression.Codec]string{
		compression.CodecZstd: "zstd",
		compression.CodecOpus: "opus",
		compression.CodecH265: "h265",
	}
	for codec, want := range cases {
		if got := codec.String(); got != want {
			t.Errorf("Codec.String() = %q, want %q", got, want)
		}
	}
}
