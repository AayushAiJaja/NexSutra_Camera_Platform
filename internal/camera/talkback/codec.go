package cameratalkback

import "math"

// DecodePCMU converts one RTP PCMU payload (8 kHz, mono) into signed 16-bit PCM.
func DecodePCMU(payload []byte) []int16 {
	pcm := make([]int16, len(payload))
	for i, value := range payload {
		u := ^value
		t := int(u&0x0f) << 3
		t += 0x84
		t <<= (u & 0x70) >> 4
		if u&0x80 != 0 {
			pcm[i] = int16(0x84 - t)
		} else {
			pcm[i] = int16(t - 0x84)
		}
	}
	return pcm
}

// EncodeTonePCMU returns one 20 ms, 8 kHz mono PCMU packet.
func EncodeTonePCMU(frequencyHz float64, amplitude float64, sampleOffset uint64) []byte {
	const samples = 160
	result := make([]byte, samples)
	for i := range result {
		phase := 2 * math.Pi * frequencyHz * float64(sampleOffset+uint64(i)) / 8000
		sample := int16(amplitude * math.Sin(phase))
		result[i] = encodeMuLaw(sample)
	}
	return result
}

func encodeMuLaw(sample int16) byte {
	const bias = 0x84
	const clip = 32635
	v := int(sample)
	mask := 0xff
	if v < 0 {
		v = -v
		mask = 0x7f
	}
	if v > clip {
		v = clip
	}
	v += bias
	exponent := 7
	for expMask := 0x4000; exponent > 0 && v&expMask == 0; expMask >>= 1 {
		exponent--
	}
	mantissa := (v >> (exponent + 3)) & 0x0f
	return byte((exponent<<4 | mantissa) ^ mask)
}
