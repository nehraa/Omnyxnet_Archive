// Package compression implements the three-codec compression engine required
// by the OmnyxNet design:
//
//   - zstd  — lossless compression for text and metadata
//   - opus  — lossy audio codec (real-time speech)
//   - h265  — lossy video codec (calls and Dream Map frames)
//
// Requirement: Networking Module §Compression Engine
package compression

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/klauspost/compress/zstd"
)

// Codec identifies the compression algorithm to use.
type Codec uint8

const (
	// CodecZstd is lossless zstd compression for text and metadata.
	CodecZstd Codec = iota
	// CodecOpus represents the Opus audio codec.  In this server-side
	// reference implementation we wrap PCM audio in a length-prefixed frame;
	// the actual Opus encode/decode happens inside the mobile SDK.
	CodecOpus
	// CodecH265 represents H.265/HEVC video compression.  As above, the
	// mobile SDK performs the actual encode/decode; this package provides
	// the framing interface.
	CodecH265
)

// String returns the human-readable codec name.
func (c Codec) String() string {
	switch c {
	case CodecZstd:
		return "zstd"
	case CodecOpus:
		return "opus"
	case CodecH265:
		return "h265"
	default:
		return fmt.Sprintf("unknown(%d)", uint8(c))
	}
}

// frameHeader is prepended to every compressed blob so the decompressor
// knows which codec was used even if the caller does not pass it explicitly.
//
//	[1 byte codec] [4 bytes original length LE]
const frameHeaderSize = 5

func writeFrameHeader(buf *bytes.Buffer, codec Codec, originalLen int) {
	buf.WriteByte(byte(codec))
	var lenBytes [4]byte
	binary.LittleEndian.PutUint32(lenBytes[:], uint32(originalLen))
	buf.Write(lenBytes[:])
}

func readFrameHeader(data []byte) (codec Codec, originalLen int, payload []byte, err error) {
	if len(data) < frameHeaderSize {
		return 0, 0, nil, fmt.Errorf("compressed frame too short (%d bytes)", len(data))
	}
	codec = Codec(data[0])
	originalLen = int(binary.LittleEndian.Uint32(data[1:5]))
	payload = data[frameHeaderSize:]
	return codec, originalLen, payload, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Compress / Decompress — public API
// ─────────────────────────────────────────────────────────────────────────────

// Compress compresses data using the specified codec and returns the framed
// output along with the achieved compression ratio.
//
// Returns (compressed, ratio, error) where ratio = len(compressed)/len(data).
func Compress(data []byte, codec Codec) ([]byte, float32, error) {
	if len(data) == 0 {
		return nil, 1.0, fmt.Errorf("compress: empty input")
	}

	var compressed []byte
	var err error

	switch codec {
	case CodecZstd:
		compressed, err = compressZstd(data)
	case CodecOpus:
		compressed, err = frameAudio(data)
	case CodecH265:
		compressed, err = frameVideo(data)
	default:
		return nil, 1.0, fmt.Errorf("compress: unknown codec %s", codec)
	}

	if err != nil {
		return nil, 1.0, fmt.Errorf("compress %s: %w", codec, err)
	}

	// Prepend frame header.
	var buf bytes.Buffer
	buf.Grow(frameHeaderSize + len(compressed))
	writeFrameHeader(&buf, codec, len(data))
	buf.Write(compressed)
	output := buf.Bytes()

	ratio := float32(len(output)) / float32(len(data))
	return output, ratio, nil
}

// Decompress decompresses a framed blob produced by Compress.
func Decompress(data []byte, codec Codec) ([]byte, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("decompress: empty input")
	}

	frameCodec, originalLen, payload, err := readFrameHeader(data)
	if err != nil {
		return nil, fmt.Errorf("decompress: %w", err)
	}

	// Honour the codec from the frame header, overriding the caller's codec.
	_ = codec
	codec = frameCodec

	switch codec {
	case CodecZstd:
		out, err := decompressZstd(payload)
		if err != nil {
			return nil, fmt.Errorf("decompress zstd: %w", err)
		}
		if len(out) != originalLen {
			return nil, fmt.Errorf("decompress: length mismatch (got %d, expected %d)", len(out), originalLen)
		}
		return out, nil

	case CodecOpus:
		return unframeAudio(payload, originalLen)

	case CodecH265:
		return unframeVideo(payload, originalLen)

	default:
		return nil, fmt.Errorf("decompress: unknown codec %s", codec)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// zstd (lossless)
// ─────────────────────────────────────────────────────────────────────────────

func compressZstd(data []byte) ([]byte, error) {
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return nil, err
	}
	defer enc.Close()
	return enc.EncodeAll(data, nil), nil
}

func decompressZstd(data []byte) ([]byte, error) {
	dec, err := zstd.NewReader(nil)
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	return dec.DecodeAll(data, nil)
}

// ─────────────────────────────────────────────────────────────────────────────
// Opus framing (server-side wrapper — encode/decode on device)
//
// The mobile SDK performs the actual Opus encode/decode against hardware
// codecs.  On the server/Go side we use gzip as a stand-in for the channel
// compression that wraps Opus frames during relay.
// ─────────────────────────────────────────────────────────────────────────────

func frameAudio(pcmData []byte) ([]byte, error) {
	// In a production relay node, this would wrap pre-encoded Opus RTP frames.
	// For P2P paths the Opus encoding happens entirely on-device; here we
	// apply gzip channel compression to the raw PCM for relay scenarios.
	var buf bytes.Buffer
	w, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(pcmData); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func unframeAudio(compressed []byte, _ int) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

// ─────────────────────────────────────────────────────────────────────────────
// H.265 framing (server-side wrapper — encode/decode on device)
// ─────────────────────────────────────────────────────────────────────────────

func frameVideo(data []byte) ([]byte, error) {
	// Mirror of the audio path: on P2P paths H.265 encoding happens on-device.
	// Here we apply deflate compression for relay scenarios.
	var buf bytes.Buffer
	w, err := flate.NewWriter(&buf, flate.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func unframeVideo(compressed []byte, _ int) ([]byte, error) {
	r := flate.NewReader(bytes.NewReader(compressed))
	defer r.Close()
	return io.ReadAll(r)
}
