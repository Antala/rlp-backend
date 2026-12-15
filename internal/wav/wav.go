// Package wav checks that a file is a WAV in the app's format: 16 kHz mono 16-bit PCM.
package wav

import (
	"encoding/binary"
	"errors"
	"math"
)

// Info is a WAV's format and the length of the data it holds.
type Info struct {
	SampleRate    int
	Channels      int
	BitsPerSample int
	DataBytes     int
}

func (info Info) Seconds() float64 {
	return float64(info.DataBytes) / float64(info.SampleRate*info.Channels*info.BitsPerSample/8)
}

// Check accepts RIFF/WAVE, PCM format 1, 16000 Hz, 1 channel and 16 bits, with a data chunk. DataBytes counts only the data the file holds.
func Check(data []byte) (Info, error) {
	info, err := read(data)
	if err != nil {
		return Info{}, err
	}
	if info.SampleRate != 16000 || info.Channels != 1 || info.BitsPerSample != 16 {
		return Info{}, errors.New("wav: not 16 kHz mono 16-bit")
	}
	return info, nil
}

// CheckRecording also requires the audio to last within 0.1 s of the recording's duration_s.
func CheckRecording(data []byte, durationSeconds float64) error {
	info, err := Check(data)
	if err != nil {
		return err
	}
	if math.Abs(info.Seconds()-durationSeconds) > 0.1 {
		return errors.New("wav: length differs from the recording's duration")
	}
	return nil
}

// CheckConsent also requires spoken consent to last at most 30.5 s.
func CheckConsent(data []byte) error {
	info, err := Check(data)
	if err != nil {
		return err
	}
	if info.Seconds() > 30.5 {
		return errors.New("wav: spoken consent is longer than 30.5 s")
	}
	return nil
}

// read walks the chunks to the first data chunk, skipping any it does not need.
func read(data []byte) (Info, error) {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return Info{}, errors.New("wav: not a RIFF/WAVE file")
	}

	var info Info
	formatSeen := false
	offset := 12
	for offset+8 <= len(data) {
		tag := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4:]))
		body := offset + 8
		remaining := len(data) - body

		if tag == "data" {
			if !formatSeen {
				return Info{}, errors.New("wav: data before its format")
			}
			// A recorder stopped mid-write can declare more data than the file holds, so count only what is present.
			info.DataBytes = min(size, remaining)
			return info, nil
		}
		if size > remaining {
			return Info{}, errors.New("wav: a chunk runs past the end of the file")
		}
		if tag == "fmt " {
			format, err := readFormat(data[body : body+size])
			if err != nil {
				return Info{}, err
			}
			info, formatSeen = format, true
		}
		offset = body + size + size%2
	}
	return Info{}, errors.New("wav: no data chunk")
}

func readFormat(chunk []byte) (Info, error) {
	if len(chunk) < 16 {
		return Info{}, errors.New("wav: format chunk too short")
	}
	if binary.LittleEndian.Uint16(chunk[0:]) != 1 {
		return Info{}, errors.New("wav: not PCM")
	}
	return Info{
		Channels:      int(binary.LittleEndian.Uint16(chunk[2:])),
		SampleRate:    int(binary.LittleEndian.Uint32(chunk[4:])),
		BitsPerSample: int(binary.LittleEndian.Uint16(chunk[14:])),
	}, nil
}
