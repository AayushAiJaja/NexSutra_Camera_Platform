// Package mediaio defines the vendor-neutral encoded-media contract shared by
// camera source adapters and the camera-agent signaling pipeline. It has no
// SDK, cgo, Pion, transport, or hardware dependencies.
package mediaio

import (
	"context"
	"sync"
	"time"
)

// Codec identifies an encoded video format supported by an agent adapter.
// Adding a codec requires separate packetization and negotiation support.
type Codec string

const (
	CodecVP8  Codec = "vp8"
	CodecH264 Codec = "h264"
)

// VideoFormat describes a source before it is opened. Implementations must
// return stable metadata for the lifetime of one source instance.
type VideoFormat struct {
	Codec           Codec
	Profile         string
	SDPFmtpLine     string
	ClockRate       uint32
	Width           int
	Height          int
	NominalDuration time.Duration
}

// Timebase says that one source timestamp tick represents Numerator /
// Denominator seconds. Both values must be nonzero for every access unit.
type Timebase struct {
	Numerator   uint32
	Denominator uint32
}

// AccessUnit is one encoded video picture. Data is owned by the consumer until
// Release is called. The source must keep Data valid and unchanged until then,
// including if Close races with a unit already returned by Read. Release is
// safe to call more than once; the source-provided callback runs at most once.
// Consumers must not access Data concurrently with Release.
type AccessUnit struct {
	Data          []byte
	Timestamp     uint64
	Timebase      Timebase
	KeyFrame      bool
	Discontinuity bool

	release     func()
	releaseOnce sync.Once
}

// NewAccessUnit transfers the supplied data lease to the consumer. The source
// must not modify or recycle data before the returned unit is released. A nil
// release callback is valid for Go-owned buffers.
func NewAccessUnit(data []byte, timestamp uint64, timebase Timebase, keyFrame, discontinuity bool, release func()) *AccessUnit {
	return &AccessUnit{
		Data: data, Timestamp: timestamp, Timebase: timebase,
		KeyFrame: keyFrame, Discontinuity: discontinuity, release: release,
	}
}

// Release returns the data lease to its source exactly once and clears Data.
func (unit *AccessUnit) Release() {
	if unit == nil {
		return
	}
	unit.releaseOnce.Do(func() {
		defer func() { unit.Data = nil }()
		if unit.release != nil {
			unit.release()
		}
	})
}

// EncodedVideoSource is a single-use, pull-based stream source.
//
// Format is available before Open and remains stable. Open may be called once
// on a newly created source. Read calls are serialized by the consumer; each
// successful call transfers one AccessUnit lease to the caller. The caller
// must Release every returned unit, including a unit returned alongside an
// error. Implementations must honor Read's context and propagate terminal
// source errors rather than silently restarting.
//
// Close is terminal and idempotent, including before Open. It may run
// concurrently with Open or Read, must return promptly, and must unblock an
// outstanding Read. It must not invalidate access units already returned to
// the consumer. A source instance is not restarted after Close or a failed
// Open; callers create a fresh source from their factory. This pull contract
// provides backpressure without an implicit queue: a callback-backed hardware
// adapter must own any bounded handoff and, based on verified SDK semantics,
// define its overflow policy and mark discontinuity when drops invalidate the
// encoded stream.
type EncodedVideoSource interface {
	Format() VideoFormat
	Open(context.Context) error
	Read(context.Context) (*AccessUnit, error)
	Close() error
}

// EncodedVideoSourceFactory creates a fresh source for each media session.
// The signaling agent inspects Format on one instance during construction and
// invokes the factory again for each session; implementations must therefore
// keep factory-created sources lightweight until Open is called.
type EncodedVideoSourceFactory func() EncodedVideoSource
