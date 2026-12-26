// SPDX-License-Identifier: MIT

// Package sbe implements wire-exact SBE 1.0 (schema 22617 v4) and FIXP
// (schema 2748 v0) codecs and TLS clients for Xynthex SBE Market Data (:9880)
// and SBE Order Entry (:9879).
package sbe

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/quantstratum/xynthex-go/types"
)

// Framing and schema constants.
const (
	SOFHLength         = 6
	SOFHEncodingSBE1LE = uint16(0xEB50)
	MaxSBEOEFrameBytes = 4096

	MDLengthPrefixBytes = 4
	MaxSBEMDFrameBytes  = 65536

	HeaderLength = 8

	SchemaIDApp       uint16 = 22617
	SchemaVersionApp  uint16 = 4
	SchemaIDFIXP      uint16 = 2748
	SchemaVersionFIXP uint16 = 0
)

// Codec errors.
var (
	ErrBufferTooShort  = errors.New("sbe buffer too short")
	ErrFrameTooLarge   = errors.New("sbe frame exceeds maximum size")
	ErrBadSOFH         = errors.New("invalid sofh header")
	ErrUnexpectedHdr   = errors.New("unexpected sbe message header")
	ErrUnknownTemplate = errors.New("unknown sbe template id")
	ErrLengthOverflow  = errors.New("sbe length exceeds uint16")
)

// MessageHeader is the 8-byte little-endian SBE message header.
type MessageHeader struct {
	BlockLength uint16
	TemplateID  uint16
	SchemaID    uint16
	Version     uint16
}

// EncodeHeader writes the 8-byte SBE header into dst[0:8].
func EncodeHeader(dst []byte, h MessageHeader) error {
	if len(dst) < HeaderLength {
		return ErrBufferTooShort
	}
	binary.LittleEndian.PutUint16(dst[0:2], h.BlockLength)
	binary.LittleEndian.PutUint16(dst[2:4], h.TemplateID)
	binary.LittleEndian.PutUint16(dst[4:6], h.SchemaID)
	binary.LittleEndian.PutUint16(dst[6:8], h.Version)
	return nil
}

// DecodeHeader reads the 8-byte SBE header from src[0:8].
func DecodeHeader(src []byte) (MessageHeader, error) {
	if len(src) < HeaderLength {
		return MessageHeader{}, ErrBufferTooShort
	}
	return MessageHeader{
		BlockLength: binary.LittleEndian.Uint16(src[0:2]),
		TemplateID:  binary.LittleEndian.Uint16(src[2:4]),
		SchemaID:    binary.LittleEndian.Uint16(src[4:6]),
		Version:     binary.LittleEndian.Uint16(src[6:8]),
	}, nil
}

// EncodeSOFH wraps an SBE payload in a 6-byte big-endian SOFH frame.
func EncodeSOFH(payload []byte) ([]byte, error) {
	total := SOFHLength + len(payload)
	if total > MaxSBEOEFrameBytes {
		return nil, fmt.Errorf("%w: %d > %d", ErrFrameTooLarge, total, MaxSBEOEFrameBytes)
	}
	out := make([]byte, total)
	binary.BigEndian.PutUint32(out[0:4], uint32(total))
	binary.BigEndian.PutUint16(out[4:6], SOFHEncodingSBE1LE)
	copy(out[6:], payload)
	return out, nil
}

// sofhFrameReader reads SOFH-framed SBE payloads while preserving partial reads
// across read deadlines and timeouts.
type sofhFrameReader struct {
	hdr         [SOFHLength]byte
	hdrRead     int
	payload     []byte
	payloadRead int
}

func (f *sofhFrameReader) reset() {
	f.hdrRead = 0
	f.payload = nil
	f.payloadRead = 0
}

func (f *sofhFrameReader) ReadFrame(r io.Reader) ([]byte, error) {
	for f.hdrRead < SOFHLength {
		n, err := r.Read(f.hdr[f.hdrRead:])
		f.hdrRead += n
		if err != nil {
			if errors.Is(err, io.EOF) && f.hdrRead > 0 {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	if f.payload == nil {
		msgLen := binary.BigEndian.Uint32(f.hdr[0:4])
		encType := binary.BigEndian.Uint16(f.hdr[4:6])
		if msgLen < SOFHLength {
			f.reset()
			return nil, fmt.Errorf("%w: length %d < %d", ErrBadSOFH, msgLen, SOFHLength)
		}
		if msgLen > MaxSBEOEFrameBytes {
			f.reset()
			return nil, fmt.Errorf("%w: %d > %d", ErrFrameTooLarge, msgLen, MaxSBEOEFrameBytes)
		}
		if encType != SOFHEncodingSBE1LE {
			f.reset()
			return nil, fmt.Errorf("%w: encoding 0x%04X != 0x%04X", ErrBadSOFH, encType, SOFHEncodingSBE1LE)
		}
		f.payload = make([]byte, int(msgLen)-SOFHLength)
		f.payloadRead = 0
	}
	for f.payloadRead < len(f.payload) {
		n, err := r.Read(f.payload[f.payloadRead:])
		f.payloadRead += n
		if f.payloadRead == len(f.payload) {
			break
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	out := f.payload
	f.reset()
	return out, nil
}

// ReadSOFH reads one SOFH-framed SBE message from r and returns the inner SBE payload.
func ReadSOFH(r io.Reader) ([]byte, error) {
	var fr sofhFrameReader
	return fr.ReadFrame(r)
}

// EncodeMDFrame wraps an SBE payload with a 4-byte little-endian length prefix.
func EncodeMDFrame(payload []byte) ([]byte, error) {
	if len(payload) > MaxSBEMDFrameBytes {
		return nil, fmt.Errorf("%w: %d > %d", ErrFrameTooLarge, len(payload), MaxSBEMDFrameBytes)
	}
	out := make([]byte, MDLengthPrefixBytes+len(payload))
	binary.LittleEndian.PutUint32(out[0:4], uint32(len(payload)))
	copy(out[4:], payload)
	return out, nil
}

// mdFrameReader reads 4-byte-LE-prefixed SBE market-data payloads while
// preserving partial reads across read deadlines and timeouts.
type mdFrameReader struct {
	hdr         [MDLengthPrefixBytes]byte
	hdrRead     int
	payload     []byte
	payloadRead int
}

func (f *mdFrameReader) reset() {
	f.hdrRead = 0
	f.payload = nil
	f.payloadRead = 0
}

func (f *mdFrameReader) ReadFrame(r io.Reader) ([]byte, error) {
	for f.hdrRead < MDLengthPrefixBytes {
		n, err := r.Read(f.hdr[f.hdrRead:])
		f.hdrRead += n
		if err != nil {
			if errors.Is(err, io.EOF) && f.hdrRead > 0 {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	if f.payload == nil {
		n := binary.LittleEndian.Uint32(f.hdr[:])
		if n == 0 || n > MaxSBEMDFrameBytes {
			f.reset()
			return nil, fmt.Errorf("%w: md length %d", ErrFrameTooLarge, n)
		}
		f.payload = make([]byte, int(n))
		f.payloadRead = 0
	}
	for f.payloadRead < len(f.payload) {
		n, err := r.Read(f.payload[f.payloadRead:])
		f.payloadRead += n
		if f.payloadRead == len(f.payload) {
			break
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	out := f.payload
	f.reset()
	return out, nil
}

// ReadMDFrame reads one 4-byte-LE-prefixed SBE market-data payload from r.
func ReadMDFrame(r io.Reader) ([]byte, error) {
	var fr mdFrameReader
	return fr.ReadFrame(r)
}

// Low-level checked composite encoders/decoders.

func putTicks128(dst []byte, offset int, v types.Uint128) {
	binary.LittleEndian.PutUint64(dst[offset:offset+8], v.Lo)
	binary.LittleEndian.PutUint64(dst[offset+8:offset+16], v.Hi)
}

func getTicks128(src []byte, offset int) types.Uint128 {
	return types.Uint128{
		Lo: binary.LittleEndian.Uint64(src[offset : offset+8]),
		Hi: binary.LittleEndian.Uint64(src[offset+8 : offset+16]),
	}
}

func putQuanta128(dst []byte, offset int, v types.Int128) {
	binary.LittleEndian.PutUint64(dst[offset:offset+8], v.Lo)
	binary.LittleEndian.PutUint64(dst[offset+8:offset+16], uint64(v.Hi))
}

func getQuanta128(src []byte, offset int) types.Int128 {
	return types.Int128{
		Lo: binary.LittleEndian.Uint64(src[offset : offset+8]),
		Hi: int64(binary.LittleEndian.Uint64(src[offset+8 : offset+16])),
	}
}

func putDec128(dst []byte, offset int, v types.Dec128) {
	binary.LittleEndian.PutUint64(dst[offset:offset+8], v.Lo)
	binary.LittleEndian.PutUint64(dst[offset+8:offset+16], uint64(v.Hi))
	dst[offset+16] = v.Scale
}

func getDec128(src []byte, offset int) types.Dec128 {
	return types.Dec128{
		Lo:    binary.LittleEndian.Uint64(src[offset : offset+8]),
		Hi:    int64(binary.LittleEndian.Uint64(src[offset+8 : offset+16])),
		Scale: src[offset+16],
	}
}

func putFixedASCII(dst []byte, offset, length int, s string) {
	end := offset + length
	for i := offset; i < end; i++ {
		dst[i] = 0
	}
	copy(dst[offset:end], s)
}

func getFixedASCII(src []byte, offset, length int) string {
	raw := src[offset : offset+length]
	return strings.TrimRight(string(raw), "\x00")
}

func appendVarBytes(buf []byte, data []byte) ([]byte, error) {
	if len(data) > math.MaxUint16 {
		return nil, ErrLengthOverflow
	}
	var lenBuf [2]byte
	binary.LittleEndian.PutUint16(lenBuf[:], uint16(len(data)))
	buf = append(buf, lenBuf[:]...)
	buf = append(buf, data...)
	return buf, nil
}

func readVarBytes(src []byte, offset int) ([]byte, int, error) {
	if offset < 0 || offset+2 > len(src) {
		return nil, offset, ErrBufferTooShort
	}
	n := int(binary.LittleEndian.Uint16(src[offset : offset+2]))
	offset += 2
	if offset+n > len(src) {
		return nil, offset, ErrBufferTooShort
	}
	out := make([]byte, n)
	copy(out, src[offset:offset+n])
	return out, offset + n, nil
}

func appendGroupHeader(buf []byte, blockLen uint16, numInGroup int) ([]byte, error) {
	if numInGroup < 0 || numInGroup > math.MaxUint16 {
		return nil, ErrLengthOverflow
	}
	var hdr [4]byte
	binary.LittleEndian.PutUint16(hdr[0:2], blockLen)
	binary.LittleEndian.PutUint16(hdr[2:4], uint16(numInGroup))
	return append(buf, hdr[:]...), nil
}

func readGroupHeader(src []byte, offset int) (blockLen int, count int, nextOffset int, err error) {
	if offset < 0 || offset+4 > len(src) {
		return 0, 0, offset, ErrBufferTooShort
	}
	blockLen = int(binary.LittleEndian.Uint16(src[offset : offset+2]))
	count = int(binary.LittleEndian.Uint16(src[offset+2 : offset+4]))
	return blockLen, count, offset + 4, nil
}

func allocMessage(templateID, schemaID, version, blockLen uint16) []byte {
	buf := make([]byte, HeaderLength+int(blockLen))
	_ = EncodeHeader(buf, MessageHeader{
		BlockLength: blockLen,
		TemplateID:  templateID,
		SchemaID:    schemaID,
		Version:     version,
	})
	return buf
}

func validateRootBlock(src []byte, expectedSchema, expectedTemplate, minBlock uint16) (hdr MessageHeader, body []byte, afterRoot int, err error) {
	hdr, err = DecodeHeader(src)
	if err != nil {
		return MessageHeader{}, nil, 0, err
	}
	if hdr.SchemaID != expectedSchema || hdr.TemplateID != expectedTemplate {
		return MessageHeader{}, nil, 0, fmt.Errorf("%w: schema=%d template=%d", ErrUnexpectedHdr, hdr.SchemaID, hdr.TemplateID)
	}
	if hdr.BlockLength < minBlock {
		return MessageHeader{}, nil, 0, fmt.Errorf("%w: blockLength %d < %d", ErrBufferTooShort, hdr.BlockLength, minBlock)
	}
	afterRoot = HeaderLength + int(hdr.BlockLength)
	if afterRoot > len(src) {
		return MessageHeader{}, nil, 0, ErrBufferTooShort
	}
	return hdr, src[HeaderLength:afterRoot], afterRoot, nil
}
