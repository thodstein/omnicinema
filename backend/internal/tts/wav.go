package tts

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// PCM is decoded mono 16-bit PCM audio.
type PCM struct {
	SampleRate int
	Samples    []int16
}

// Duration returns the audio length.
func (p PCM) Duration() float64 {
	if p.SampleRate <= 0 {
		return 0
	}
	return float64(len(p.Samples)) / float64(p.SampleRate)
}

// ParseWAV decodes a RIFF/WAVE file (16/8-bit PCM or 32-bit IEEE float, mono
// or stereo) into mono 16-bit samples. Piper 1.9+ emits IEEE float32 WAVs.
func ParseWAV(data []byte) (PCM, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return PCM{}, errors.New("некорректный WAV: нет RIFF/WAVE заголовка")
	}
	var (
		audioFormat   uint16
		channels      uint16
		sampleRate    int
		bitsPerSample uint16
		pcmData       []byte
		foundFmt      bool
	)
	offset := 12
	for offset+8 <= len(data) {
		chunkID := string(data[offset : offset+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		offset += 8
		if chunkSize < 0 || offset+chunkSize > len(data) {
			// Tolerate truncated final chunk when data chunk size overshoots.
			if chunkID == "data" && offset < len(data) {
				chunkSize = len(data) - offset
			} else {
				break
			}
		}
		chunk := data[offset : offset+chunkSize]
		switch chunkID {
		case "fmt ":
			if len(chunk) < 16 {
				return PCM{}, errors.New("некорректный WAV: короткий fmt")
			}
			audioFormat = binary.LittleEndian.Uint16(chunk[0:2])
			channels = binary.LittleEndian.Uint16(chunk[2:4])
			sampleRate = int(binary.LittleEndian.Uint32(chunk[4:8]))
			bitsPerSample = binary.LittleEndian.Uint16(chunk[14:16])
			foundFmt = true
		case "data":
			pcmData = chunk
		}
		offset += chunkSize
		if chunkSize%2 == 1 && offset < len(data) {
			offset++
		}
	}
	if !foundFmt || (audioFormat != 1 && audioFormat != 3) {
		return PCM{}, errors.New("поддерживается только WAV PCM (format=1) или IEEE float (format=3)")
	}
	if channels < 1 || channels > 2 || sampleRate <= 0 {
		return PCM{}, fmt.Errorf("некорректные параметры WAV: channels=%d rate=%d", channels, sampleRate)
	}
	if len(pcmData) == 0 {
		return PCM{}, errors.New("WAV не содержит аудиоданных")
	}
	bytesPerSample := 0
	if audioFormat == 3 {
		if bitsPerSample != 32 {
			return PCM{}, fmt.Errorf("неподдерживаемая разрядность IEEE float WAV: %d", bitsPerSample)
		}
		bytesPerSample = 4
	} else {
		switch bitsPerSample {
		case 16:
			bytesPerSample = 2
		case 8:
			bytesPerSample = 1
		default:
			return PCM{}, fmt.Errorf("неподдерживаемая разрядность WAV: %d", bitsPerSample)
		}
	}
	samples := make([]int16, 0, len(pcmData)/(int(channels)*bytesPerSample))
	switch {
	case audioFormat == 3:
		frame := int(channels) * 4
		for i := 0; i+frame <= len(pcmData); i += frame {
			var sum float64
			for ch := 0; ch < int(channels); ch++ {
				bits := binary.LittleEndian.Uint32(pcmData[i+ch*4 : i+ch*4+4])
				sum += float64(math.Float32frombits(bits))
			}
			value := sum / float64(channels)
			if value > 1 {
				value = 1
			} else if value < -1 {
				value = -1
			}
			samples = append(samples, int16(math.Round(value*32767)))
		}
	case bitsPerSample == 16:
		frame := int(channels) * 2
		for i := 0; i+frame <= len(pcmData); i += frame {
			var sum int32
			for ch := 0; ch < int(channels); ch++ {
				sum += int32(int16(binary.LittleEndian.Uint16(pcmData[i+ch*2 : i+ch*2+2])))
			}
			samples = append(samples, int16(sum/int32(channels)))
		}
	case bitsPerSample == 8:
		frame := int(channels)
		for i := 0; i+frame <= len(pcmData); i += frame {
			var sum int32
			for ch := 0; ch < int(channels); ch++ {
				sum += int32((int16(pcmData[i+ch]) - 128) << 8)
			}
			samples = append(samples, int16(sum/int32(channels)))
		}
	default:
		return PCM{}, fmt.Errorf("неподдерживаемая разрядность WAV: %d", bitsPerSample)
	}
	return PCM{SampleRate: sampleRate, Samples: samples}, nil
}

// EncodeWAV encodes mono 16-bit PCM into a RIFF/WAVE file.
func EncodeWAV(samples []int16, sampleRate int) []byte {
	if sampleRate <= 0 {
		sampleRate = 22050
	}
	dataSize := len(samples) * 2
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 1)
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	for i, s := range samples {
		binary.LittleEndian.PutUint16(buf[44+i*2:46+i*2], uint16(s))
	}
	return buf
}

// ResampleMono linearly resamples mono 16-bit PCM.
func ResampleMono(samples []int16, fromRate, toRate int) []int16 {
	if fromRate == toRate || fromRate <= 0 || toRate <= 0 || len(samples) == 0 {
		return samples
	}
	outLen := int(math.Round(float64(len(samples)) * float64(toRate) / float64(fromRate)))
	if outLen < 1 {
		outLen = 1
	}
	out := make([]int16, outLen)
	ratio := float64(fromRate) / float64(toRate)
	for i := 0; i < outLen; i++ {
		pos := float64(i) * ratio
		idx := int(pos)
		frac := pos - float64(idx)
		if idx >= len(samples) {
			out[i] = samples[len(samples)-1]
			continue
		}
		next := idx + 1
		if next >= len(samples) {
			next = idx
		}
		val := float64(samples[idx])*(1-frac) + float64(samples[next])*frac
		out[i] = int16(math.Round(val))
	}
	return out
}
