package cameratalkback

import "sync"

type Stats struct {
	CameraID         string       `json:"camera_id"`
	Path             string       `json:"path"`
	Codec            string       `json:"codec"`
	SampleRate       int          `json:"sample_rate_hz"`
	Channels         int          `json:"channels"`
	PublisherPackets uint64       `json:"publisher_packets"`
	PublisherBytes   uint64       `json:"publisher_bytes"`
	ReceiverPackets  uint64       `json:"receiver_packets"`
	ReceiverBytes    uint64       `json:"receiver_bytes"`
	SequenceLoss     uint64       `json:"sequence_loss"`
	MalformedPackets uint64       `json:"malformed_packets"`
	Speaker          SpeakerStats `json:"speaker"`
}

type counters struct {
	mu sync.Mutex
	Stats
}

func (c *counters) update(fn func(*Stats)) {
	c.mu.Lock()
	fn(&c.Stats)
	c.mu.Unlock()
}

func (c *counters) snapshot(sink SpeakerSink) Stats {
	c.mu.Lock()
	result := c.Stats
	c.mu.Unlock()
	if sink != nil {
		result.Speaker = sink.Snapshot()
	}
	return result
}
