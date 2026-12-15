// Package wavtest generates WAV files for tests: sine tones, never speech.
package wavtest

import (
	"encoding/binary"
	"math"
)

// Chunk is a RIFF chunk placed before `fmt `.
type Chunk struct {
	Tag  string
	Body []byte
}

// Options describe a generated file. The zero value of a field means the app's own format.
type Options struct {
	Seconds       float64
	SampleRate    int
	Channels      int
	BitsPerSample int
	FormatCode    int
	Leading       []Chunk
}

// Sine is a 440 Hz tone in the app's format: 16 kHz mono 16-bit PCM.
func Sine(seconds float64) []byte {
	return Encode(Options{Seconds: seconds})
}

func Encode(options Options) []byte {
	options = withDefaults(options)
	sampleBytes := options.BitsPerSample / 8
	blockAlign := options.Channels * sampleBytes
	frames := int(options.Seconds * float64(options.SampleRate))
	data := make([]byte, 0, frames*blockAlign)
	for frame := range frames {
		sample := int32(0.25 * math.MaxInt32 * math.Sin(2*math.Pi*440*float64(frame)/float64(options.SampleRate)))
		var encoded [4]byte
		binary.LittleEndian.PutUint32(encoded[:], uint32(sample))
		for range options.Channels {
			data = append(data, encoded[4-sampleBytes:]...)
		}
	}

	format := make([]byte, 16)
	binary.LittleEndian.PutUint16(format[0:], uint16(options.FormatCode))
	binary.LittleEndian.PutUint16(format[2:], uint16(options.Channels))
	binary.LittleEndian.PutUint32(format[4:], uint32(options.SampleRate))
	binary.LittleEndian.PutUint32(format[8:], uint32(options.SampleRate*blockAlign))
	binary.LittleEndian.PutUint16(format[12:], uint16(blockAlign))
	binary.LittleEndian.PutUint16(format[14:], uint16(options.BitsPerSample))

	body := []byte("WAVE")
	for _, chunk := range options.Leading {
		body = appendChunk(body, chunk.Tag, chunk.Body)
	}
	body = appendChunk(body, "fmt ", format)
	body = appendChunk(body, "data", data)
	return appendChunk(nil, "RIFF", body)
}

func withDefaults(options Options) Options {
	if options.SampleRate == 0 {
		options.SampleRate = 16000
	}
	if options.Channels == 0 {
		options.Channels = 1
	}
	if options.BitsPerSample == 0 {
		options.BitsPerSample = 16
	}
	if options.FormatCode == 0 {
		options.FormatCode = 1
	}
	return options
}

func appendChunk(buffer []byte, tag string, body []byte) []byte {
	buffer = append(buffer, tag...)
	buffer = binary.LittleEndian.AppendUint32(buffer, uint32(len(body)))
	buffer = append(buffer, body...)
	if len(body)%2 == 1 {
		buffer = append(buffer, 0)
	}
	return buffer
}
