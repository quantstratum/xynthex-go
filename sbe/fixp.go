// SPDX-License-Identifier: MIT

package sbe

import (
	"encoding/binary"
	"fmt"
	"strconv"
)

// FIXP template IDs (Schema 2748, Version 0).
const (
	TemplateFIXPNegotiate            uint16 = 1
	TemplateFIXPNegotiationResponse  uint16 = 2
	TemplateFIXPNegotiationReject    uint16 = 3
	TemplateFIXPEstablish            uint16 = 5
	TemplateFIXPEstablishmentAck     uint16 = 6
	TemplateFIXPEstablishmentReject  uint16 = 7
	TemplateFIXPSequence             uint16 = 8
	TemplateFIXPContext              uint16 = 9
	TemplateFIXPUnsequencedHeartbeat uint16 = 10
	TemplateFIXPRetransmitRequest    uint16 = 11
	TemplateFIXPRetransmission       uint16 = 12
	TemplateFIXPRetransmitReject     uint16 = 13
	TemplateFIXPTerminate            uint16 = 14
	TemplateFIXPFinishedSending      uint16 = 15
	TemplateFIXPFinishedReceiving    uint16 = 16
	TemplateFIXPApplied              uint16 = 17
	TemplateFIXPNotApplied           uint16 = 18
)

// FIXP client/server flow types.
const (
	FIXPFlowIdempotent  uint8 = 1
	FIXPFlowUnsequenced uint8 = 2
)

// FIXPNegotiationRejectCodeName returns the FIXP NegotiationReject code name
// for known codes (0..3), or the numeric code string for unknown codes.
func FIXPNegotiationRejectCodeName(code uint8) string {
	switch code {
	case 0:
		return "Credentials"
	case 1:
		return "FlowTypeNotSupported"
	case 2:
		return "DuplicateId"
	case 3:
		return "Unspecified"
	default:
		return strconv.FormatUint(uint64(code), 10)
	}
}

// FIXPEstablishmentRejectCodeName returns the FIXP EstablishmentReject code name
// for known codes (0..5), or the numeric code string for unknown codes.
func FIXPEstablishmentRejectCodeName(code uint8) string {
	switch code {
	case 0:
		return "Unnegotiated"
	case 1:
		return "AlreadyEstablished"
	case 2:
		return "SessionBlocked"
	case 3:
		return "KeepaliveInterval"
	case 4:
		return "Credentials"
	case 5:
		return "Unspecified"
	default:
		return strconv.FormatUint(uint64(code), 10)
	}
}

// FIXPMessage is implemented by all decoded FIXP session messages (schema 2748 v0).
type FIXPMessage interface {
	FIXPTemplateID() uint16
}

// FIXPNegotiate (template 1, blockLength 25).
type FIXPNegotiate struct {
	SessionID   [16]byte
	Timestamp   uint64
	ClientFlow  uint8
	Credentials []byte
}

func (m *FIXPNegotiate) FIXPTemplateID() uint16 { return TemplateFIXPNegotiate }

// Encode serializes FIXPNegotiate to SBE bytes.
func (m *FIXPNegotiate) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPNegotiate, SchemaIDFIXP, SchemaVersionFIXP, 25)
	b := buf[HeaderLength:]
	copy(b[0:16], m.SessionID[:])
	binary.LittleEndian.PutUint64(b[16:24], m.Timestamp)
	b[24] = m.ClientFlow
	return appendVarBytes(buf, m.Credentials)
}

// FIXPNegotiationResponse (template 2, blockLength 25).
type FIXPNegotiationResponse struct {
	SessionID        [16]byte
	RequestTimestamp uint64
	ServerFlow       uint8
	Credentials      []byte
}

func (m *FIXPNegotiationResponse) FIXPTemplateID() uint16 { return TemplateFIXPNegotiationResponse }

// Encode serializes FIXPNegotiationResponse to SBE bytes.
func (m *FIXPNegotiationResponse) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPNegotiationResponse, SchemaIDFIXP, SchemaVersionFIXP, 25)
	b := buf[HeaderLength:]
	copy(b[0:16], m.SessionID[:])
	binary.LittleEndian.PutUint64(b[16:24], m.RequestTimestamp)
	b[24] = m.ServerFlow
	return appendVarBytes(buf, m.Credentials)
}

// FIXPNegotiationReject (template 3, blockLength 25).
type FIXPNegotiationReject struct {
	SessionID        [16]byte
	RequestTimestamp uint64
	Code             uint8
	Reason           string
}

func (m *FIXPNegotiationReject) FIXPTemplateID() uint16 { return TemplateFIXPNegotiationReject }

// Encode serializes FIXPNegotiationReject to SBE bytes.
func (m *FIXPNegotiationReject) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPNegotiationReject, SchemaIDFIXP, SchemaVersionFIXP, 25)
	b := buf[HeaderLength:]
	copy(b[0:16], m.SessionID[:])
	binary.LittleEndian.PutUint64(b[16:24], m.RequestTimestamp)
	b[24] = m.Code
	return appendVarBytes(buf, []byte(m.Reason))
}

// FIXPEstablish (template 5, blockLength 36).
type FIXPEstablish struct {
	SessionID         [16]byte
	Timestamp         uint64
	KeepaliveInterval uint32
	NextSeqNo         uint64
	Credentials       []byte
}

func (m *FIXPEstablish) FIXPTemplateID() uint16 { return TemplateFIXPEstablish }

// Encode serializes FIXPEstablish to SBE bytes.
func (m *FIXPEstablish) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPEstablish, SchemaIDFIXP, SchemaVersionFIXP, 36)
	b := buf[HeaderLength:]
	copy(b[0:16], m.SessionID[:])
	binary.LittleEndian.PutUint64(b[16:24], m.Timestamp)
	binary.LittleEndian.PutUint32(b[24:28], m.KeepaliveInterval)
	binary.LittleEndian.PutUint64(b[28:36], m.NextSeqNo)
	return appendVarBytes(buf, m.Credentials)
}

// FIXPEstablishmentAck (template 6, blockLength 36).
type FIXPEstablishmentAck struct {
	SessionID         [16]byte
	RequestTimestamp  uint64
	KeepaliveInterval uint32
	NextSeqNo         uint64
}

func (m *FIXPEstablishmentAck) FIXPTemplateID() uint16 { return TemplateFIXPEstablishmentAck }

// Encode serializes FIXPEstablishmentAck to SBE bytes.
func (m *FIXPEstablishmentAck) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPEstablishmentAck, SchemaIDFIXP, SchemaVersionFIXP, 36)
	b := buf[HeaderLength:]
	copy(b[0:16], m.SessionID[:])
	binary.LittleEndian.PutUint64(b[16:24], m.RequestTimestamp)
	binary.LittleEndian.PutUint32(b[24:28], m.KeepaliveInterval)
	binary.LittleEndian.PutUint64(b[28:36], m.NextSeqNo)
	return buf, nil
}

// FIXPEstablishmentReject (template 7, blockLength 25).
type FIXPEstablishmentReject struct {
	SessionID        [16]byte
	RequestTimestamp uint64
	Code             uint8
	Reason           string
}

func (m *FIXPEstablishmentReject) FIXPTemplateID() uint16 { return TemplateFIXPEstablishmentReject }

// Encode serializes FIXPEstablishmentReject to SBE bytes.
func (m *FIXPEstablishmentReject) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPEstablishmentReject, SchemaIDFIXP, SchemaVersionFIXP, 25)
	b := buf[HeaderLength:]
	copy(b[0:16], m.SessionID[:])
	binary.LittleEndian.PutUint64(b[16:24], m.RequestTimestamp)
	b[24] = m.Code
	return appendVarBytes(buf, []byte(m.Reason))
}

// FIXPSequence (template 8, blockLength 8).
type FIXPSequence struct {
	NextSeqNo uint64
}

func (m *FIXPSequence) FIXPTemplateID() uint16 { return TemplateFIXPSequence }

// Encode serializes FIXPSequence to SBE bytes.
func (m *FIXPSequence) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPSequence, SchemaIDFIXP, SchemaVersionFIXP, 8)
	binary.LittleEndian.PutUint64(buf[HeaderLength:HeaderLength+8], m.NextSeqNo)
	return buf, nil
}

// FIXPContext (template 9, blockLength 24).
type FIXPContext struct {
	SessionID [16]byte
	NextSeqNo uint64
}

func (m *FIXPContext) FIXPTemplateID() uint16 { return TemplateFIXPContext }

// Encode serializes FIXPContext to SBE bytes.
func (m *FIXPContext) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPContext, SchemaIDFIXP, SchemaVersionFIXP, 24)
	b := buf[HeaderLength:]
	copy(b[0:16], m.SessionID[:])
	binary.LittleEndian.PutUint64(b[16:24], m.NextSeqNo)
	return buf, nil
}

// FIXPUnsequencedHeartbeat (template 10, blockLength 0).
type FIXPUnsequencedHeartbeat struct{}

func (m *FIXPUnsequencedHeartbeat) FIXPTemplateID() uint16 { return TemplateFIXPUnsequencedHeartbeat }

// Encode serializes FIXPUnsequencedHeartbeat to SBE bytes.
func (m *FIXPUnsequencedHeartbeat) Encode() ([]byte, error) {
	return allocMessage(TemplateFIXPUnsequencedHeartbeat, SchemaIDFIXP, SchemaVersionFIXP, 0), nil
}

// FIXPRetransmitRequest (template 11, blockLength 36).
type FIXPRetransmitRequest struct {
	SessionID [16]byte
	Timestamp uint64
	FromSeqNo uint64
	Count     uint32
}

func (m *FIXPRetransmitRequest) FIXPTemplateID() uint16 { return TemplateFIXPRetransmitRequest }

// Encode serializes FIXPRetransmitRequest to SBE bytes.
func (m *FIXPRetransmitRequest) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPRetransmitRequest, SchemaIDFIXP, SchemaVersionFIXP, 36)
	b := buf[HeaderLength:]
	copy(b[0:16], m.SessionID[:])
	binary.LittleEndian.PutUint64(b[16:24], m.Timestamp)
	binary.LittleEndian.PutUint64(b[24:32], m.FromSeqNo)
	binary.LittleEndian.PutUint32(b[32:36], m.Count)
	return buf, nil
}

// FIXPRetransmission (template 12, blockLength 36).
type FIXPRetransmission struct {
	SessionID        [16]byte
	RequestTimestamp uint64
	NextSeqNo        uint64
	Count            uint32
}

func (m *FIXPRetransmission) FIXPTemplateID() uint16 { return TemplateFIXPRetransmission }

// Encode serializes FIXPRetransmission to SBE bytes.
func (m *FIXPRetransmission) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPRetransmission, SchemaIDFIXP, SchemaVersionFIXP, 36)
	b := buf[HeaderLength:]
	copy(b[0:16], m.SessionID[:])
	binary.LittleEndian.PutUint64(b[16:24], m.RequestTimestamp)
	binary.LittleEndian.PutUint64(b[24:32], m.NextSeqNo)
	binary.LittleEndian.PutUint32(b[32:36], m.Count)
	return buf, nil
}

// FIXPRetransmitReject (template 13, blockLength 25).
type FIXPRetransmitReject struct {
	SessionID        [16]byte
	RequestTimestamp uint64
	Code             uint8
	Reason           string
}

func (m *FIXPRetransmitReject) FIXPTemplateID() uint16 { return TemplateFIXPRetransmitReject }

// Encode serializes FIXPRetransmitReject to SBE bytes.
func (m *FIXPRetransmitReject) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPRetransmitReject, SchemaIDFIXP, SchemaVersionFIXP, 25)
	b := buf[HeaderLength:]
	copy(b[0:16], m.SessionID[:])
	binary.LittleEndian.PutUint64(b[16:24], m.RequestTimestamp)
	b[24] = m.Code
	return appendVarBytes(buf, []byte(m.Reason))
}

// FIXPTerminate (template 14, blockLength 17).
type FIXPTerminate struct {
	SessionID [16]byte
	Code      uint8
	Reason    string
}

func (m *FIXPTerminate) FIXPTemplateID() uint16 { return TemplateFIXPTerminate }

// Encode serializes FIXPTerminate to SBE bytes.
func (m *FIXPTerminate) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPTerminate, SchemaIDFIXP, SchemaVersionFIXP, 17)
	b := buf[HeaderLength:]
	copy(b[0:16], m.SessionID[:])
	b[16] = m.Code
	return appendVarBytes(buf, []byte(m.Reason))
}

// FIXPFinishedSending (template 15, blockLength 24).
type FIXPFinishedSending struct {
	SessionID [16]byte
	LastSeqNo uint64
}

func (m *FIXPFinishedSending) FIXPTemplateID() uint16 { return TemplateFIXPFinishedSending }

// Encode serializes FIXPFinishedSending to SBE bytes.
func (m *FIXPFinishedSending) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPFinishedSending, SchemaIDFIXP, SchemaVersionFIXP, 24)
	b := buf[HeaderLength:]
	copy(b[0:16], m.SessionID[:])
	binary.LittleEndian.PutUint64(b[16:24], m.LastSeqNo)
	return buf, nil
}

// FIXPFinishedReceiving (template 16, blockLength 16).
type FIXPFinishedReceiving struct {
	SessionID [16]byte
}

func (m *FIXPFinishedReceiving) FIXPTemplateID() uint16 { return TemplateFIXPFinishedReceiving }

// Encode serializes FIXPFinishedReceiving to SBE bytes.
func (m *FIXPFinishedReceiving) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPFinishedReceiving, SchemaIDFIXP, SchemaVersionFIXP, 16)
	copy(buf[HeaderLength:HeaderLength+16], m.SessionID[:])
	return buf, nil
}

// FIXPApplied (template 17, blockLength 12).
type FIXPApplied struct {
	FromSeqNo uint64
	Count     uint32
}

func (m *FIXPApplied) FIXPTemplateID() uint16 { return TemplateFIXPApplied }

// Encode serializes FIXPApplied to SBE bytes.
func (m *FIXPApplied) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPApplied, SchemaIDFIXP, SchemaVersionFIXP, 12)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FromSeqNo)
	binary.LittleEndian.PutUint32(b[8:12], m.Count)
	return buf, nil
}

// FIXPNotApplied (template 18, blockLength 12).
type FIXPNotApplied struct {
	FromSeqNo uint64
	Count     uint32
}

func (m *FIXPNotApplied) FIXPTemplateID() uint16 { return TemplateFIXPNotApplied }

// Encode serializes FIXPNotApplied to SBE bytes.
func (m *FIXPNotApplied) Encode() ([]byte, error) {
	buf := allocMessage(TemplateFIXPNotApplied, SchemaIDFIXP, SchemaVersionFIXP, 12)
	b := buf[HeaderLength:]
	binary.LittleEndian.PutUint64(b[0:8], m.FromSeqNo)
	binary.LittleEndian.PutUint32(b[8:12], m.Count)
	return buf, nil
}

// DecodeFIXP decodes any FIXP session message (schema 2748 v0, templates 1..18).
func DecodeFIXP(src []byte) (FIXPMessage, error) {
	hdr, err := DecodeHeader(src)
	if err != nil {
		return nil, err
	}
	if hdr.SchemaID != SchemaIDFIXP {
		return nil, fmt.Errorf("%w: expected fixp schema %d, got %d", ErrUnexpectedHdr, SchemaIDFIXP, hdr.SchemaID)
	}

	switch hdr.TemplateID {
	case TemplateFIXPNegotiate:
		_, b, off, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPNegotiate, 25)
		if err != nil {
			return nil, err
		}
		creds, _, err := readVarBytes(src, off)
		if err != nil {
			return nil, err
		}
		m := &FIXPNegotiate{
			Timestamp:   binary.LittleEndian.Uint64(b[16:24]),
			ClientFlow:  b[24],
			Credentials: creds,
		}
		copy(m.SessionID[:], b[0:16])
		return m, nil

	case TemplateFIXPNegotiationResponse:
		_, b, off, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPNegotiationResponse, 25)
		if err != nil {
			return nil, err
		}
		creds, _, err := readVarBytes(src, off)
		if err != nil {
			return nil, err
		}
		m := &FIXPNegotiationResponse{
			RequestTimestamp: binary.LittleEndian.Uint64(b[16:24]),
			ServerFlow:       b[24],
			Credentials:      creds,
		}
		copy(m.SessionID[:], b[0:16])
		return m, nil

	case TemplateFIXPNegotiationReject:
		_, b, off, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPNegotiationReject, 25)
		if err != nil {
			return nil, err
		}
		reason, _, err := readVarBytes(src, off)
		if err != nil {
			return nil, err
		}
		m := &FIXPNegotiationReject{
			RequestTimestamp: binary.LittleEndian.Uint64(b[16:24]),
			Code:             b[24],
			Reason:           string(reason),
		}
		copy(m.SessionID[:], b[0:16])
		return m, nil

	case TemplateFIXPEstablish:
		_, b, off, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPEstablish, 36)
		if err != nil {
			return nil, err
		}
		creds, _, err := readVarBytes(src, off)
		if err != nil {
			return nil, err
		}
		m := &FIXPEstablish{
			Timestamp:         binary.LittleEndian.Uint64(b[16:24]),
			KeepaliveInterval: binary.LittleEndian.Uint32(b[24:28]),
			NextSeqNo:         binary.LittleEndian.Uint64(b[28:36]),
			Credentials:       creds,
		}
		copy(m.SessionID[:], b[0:16])
		return m, nil

	case TemplateFIXPEstablishmentAck:
		_, b, _, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPEstablishmentAck, 36)
		if err != nil {
			return nil, err
		}
		m := &FIXPEstablishmentAck{
			RequestTimestamp:  binary.LittleEndian.Uint64(b[16:24]),
			KeepaliveInterval: binary.LittleEndian.Uint32(b[24:28]),
			NextSeqNo:         binary.LittleEndian.Uint64(b[28:36]),
		}
		copy(m.SessionID[:], b[0:16])
		return m, nil

	case TemplateFIXPEstablishmentReject:
		_, b, off, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPEstablishmentReject, 25)
		if err != nil {
			return nil, err
		}
		reason, _, err := readVarBytes(src, off)
		if err != nil {
			return nil, err
		}
		m := &FIXPEstablishmentReject{
			RequestTimestamp: binary.LittleEndian.Uint64(b[16:24]),
			Code:             b[24],
			Reason:           string(reason),
		}
		copy(m.SessionID[:], b[0:16])
		return m, nil

	case TemplateFIXPSequence:
		_, b, _, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPSequence, 8)
		if err != nil {
			return nil, err
		}
		return &FIXPSequence{NextSeqNo: binary.LittleEndian.Uint64(b[0:8])}, nil

	case TemplateFIXPContext:
		_, b, _, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPContext, 24)
		if err != nil {
			return nil, err
		}
		m := &FIXPContext{NextSeqNo: binary.LittleEndian.Uint64(b[16:24])}
		copy(m.SessionID[:], b[0:16])
		return m, nil

	case TemplateFIXPUnsequencedHeartbeat:
		_, _, _, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPUnsequencedHeartbeat, 0)
		if err != nil {
			return nil, err
		}
		return &FIXPUnsequencedHeartbeat{}, nil

	case TemplateFIXPRetransmitRequest:
		_, b, _, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPRetransmitRequest, 36)
		if err != nil {
			return nil, err
		}
		m := &FIXPRetransmitRequest{
			Timestamp: binary.LittleEndian.Uint64(b[16:24]),
			FromSeqNo: binary.LittleEndian.Uint64(b[24:32]),
			Count:     binary.LittleEndian.Uint32(b[32:36]),
		}
		copy(m.SessionID[:], b[0:16])
		return m, nil

	case TemplateFIXPRetransmission:
		_, b, _, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPRetransmission, 36)
		if err != nil {
			return nil, err
		}
		m := &FIXPRetransmission{
			RequestTimestamp: binary.LittleEndian.Uint64(b[16:24]),
			NextSeqNo:        binary.LittleEndian.Uint64(b[24:32]),
			Count:            binary.LittleEndian.Uint32(b[32:36]),
		}
		copy(m.SessionID[:], b[0:16])
		return m, nil

	case TemplateFIXPRetransmitReject:
		_, b, off, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPRetransmitReject, 25)
		if err != nil {
			return nil, err
		}
		reason, _, err := readVarBytes(src, off)
		if err != nil {
			return nil, err
		}
		m := &FIXPRetransmitReject{
			RequestTimestamp: binary.LittleEndian.Uint64(b[16:24]),
			Code:             b[24],
			Reason:           string(reason),
		}
		copy(m.SessionID[:], b[0:16])
		return m, nil

	case TemplateFIXPTerminate:
		_, b, off, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPTerminate, 17)
		if err != nil {
			return nil, err
		}
		reason, _, err := readVarBytes(src, off)
		if err != nil {
			return nil, err
		}
		m := &FIXPTerminate{
			Code:   b[16],
			Reason: string(reason),
		}
		copy(m.SessionID[:], b[0:16])
		return m, nil

	case TemplateFIXPFinishedSending:
		_, b, _, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPFinishedSending, 24)
		if err != nil {
			return nil, err
		}
		m := &FIXPFinishedSending{LastSeqNo: binary.LittleEndian.Uint64(b[16:24])}
		copy(m.SessionID[:], b[0:16])
		return m, nil

	case TemplateFIXPFinishedReceiving:
		_, b, _, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPFinishedReceiving, 16)
		if err != nil {
			return nil, err
		}
		m := &FIXPFinishedReceiving{}
		copy(m.SessionID[:], b[0:16])
		return m, nil

	case TemplateFIXPApplied:
		_, b, _, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPApplied, 12)
		if err != nil {
			return nil, err
		}
		return &FIXPApplied{
			FromSeqNo: binary.LittleEndian.Uint64(b[0:8]),
			Count:     binary.LittleEndian.Uint32(b[8:12]),
		}, nil

	case TemplateFIXPNotApplied:
		_, b, _, err := validateRootBlock(src, SchemaIDFIXP, TemplateFIXPNotApplied, 12)
		if err != nil {
			return nil, err
		}
		return &FIXPNotApplied{
			FromSeqNo: binary.LittleEndian.Uint64(b[0:8]),
			Count:     binary.LittleEndian.Uint32(b[8:12]),
		}, nil

	default:
		return nil, fmt.Errorf("%w: fixp template %d", ErrUnknownTemplate, hdr.TemplateID)
	}
}
