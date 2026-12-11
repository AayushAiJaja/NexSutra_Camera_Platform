package cameratalkback

import (
	"errors"
	"math"
	"sync"
)

const sampleRate = 8000
const speakerWindowSamples = sampleRate / 50

// SpeakerSink is the replaceable boundary for a real camera speaker adapter.
type SpeakerSink interface {
	WritePCM([]int16) error
	Snapshot() SpeakerStats
}

type SpeakerStats struct {
	Samples       uint64  `json:"samples"`
	RMS           float64 `json:"rms"`
	ToneFrequency float64 `json:"tone_frequency_hz"`
	WindowSamples uint64  `json:"window_samples"`
	WindowRMS     float64 `json:"window_rms"`
}

// MemorySpeaker validates decoded audio without requiring audio hardware. It
// retains at most maxSamples and reports measurable signal statistics.
type MemorySpeaker struct {
	mu         sync.Mutex
	max        int
	samples    []int16
	sumSquares float64
	total      uint64
	window     []int16
	windowAt   int
	windowN    int
	windowSum  float64
}

func NewMemorySpeaker(maxSamples int) *MemorySpeaker {
	if maxSamples <= 0 {
		maxSamples = sampleRate * 10
	}
	return &MemorySpeaker{max: maxSamples, samples: make([]int16, 0, min(maxSamples, sampleRate*2)), window: make([]int16, speakerWindowSamples)}
}

func (s *MemorySpeaker) WritePCM(pcm []int16) error {
	if len(pcm) == 0 {
		return errors.New("empty decoded audio frame")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sample := range pcm {
		square := float64(sample) * float64(sample)
		s.sumSquares += square
		if s.windowN == len(s.window) {
			old := float64(s.window[s.windowAt])
			s.windowSum -= old * old
		} else {
			s.windowN++
		}
		s.window[s.windowAt] = sample
		s.windowSum += square
		s.windowAt = (s.windowAt + 1) % len(s.window)
	}
	s.total += uint64(len(pcm))
	remaining := s.max - len(s.samples)
	if remaining > 0 {
		samples := pcm
		if len(samples) > remaining {
			samples = samples[:remaining]
		}
		s.samples = append(s.samples, samples...)
	}
	return nil
}

func (s *MemorySpeaker) Snapshot() SpeakerStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := len(s.samples)
	if count == 0 || s.total == 0 {
		return SpeakerStats{}
	}
	var crossings int
	for i := 1; i < count; i++ {
		if (s.samples[i-1] < 0 && s.samples[i] >= 0) || (s.samples[i-1] >= 0 && s.samples[i] < 0) {
			crossings++
		}
	}
	frequency := float64(crossings) * sampleRate / (2 * float64(count-1))
	return SpeakerStats{
		Samples:       s.total,
		RMS:           math.Sqrt(s.sumSquares / float64(s.total)),
		ToneFrequency: frequency,
		WindowSamples: uint64(s.windowN),
		WindowRMS:     math.Sqrt(s.windowSum / float64(s.windowN)),
	}
}
