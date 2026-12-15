package wav

import (
	"encoding/binary"
	"testing"

	"github.com/Antala/rlp-backend/internal/wavtest"
)

func TestCheckAcceptsTheAppFormat(t *testing.T) {
	info, err := Check(wavtest.Sine(2.5))

	if err != nil {
		t.Fatal(err)
	}
	if info.DataBytes != 80000 || info.Seconds() != 2.5 {
		t.Errorf("info = %+v, %v s; want 80000 bytes, 2.5 s", info, info.Seconds())
	}
}

func TestCheckRefusesAnotherFormat(t *testing.T) {
	cases := map[string]wavtest.Options{
		"44.1 kHz":   {Seconds: 1, SampleRate: 44100},
		"8 kHz":      {Seconds: 1, SampleRate: 8000},
		"stereo":     {Seconds: 1, Channels: 2},
		"8-bit":      {Seconds: 1, BitsPerSample: 8},
		"24-bit":     {Seconds: 1, BitsPerSample: 24},
		"float":      {Seconds: 1, FormatCode: 3},
		"extensible": {Seconds: 1, FormatCode: 0xFFFE},
	}
	for name, options := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Check(wavtest.Encode(options))

			if err == nil {
				t.Error("accepted, want refused")
			}
		})
	}
}

func TestCheckRefusesAFileThatIsNotWAV(t *testing.T) {
	file := wavtest.Sine(1)
	cases := map[string][]byte{
		"empty":     {},
		"too short": file[:10],
		"not RIFF":  append([]byte("RIFX"), file[4:]...),
		"not WAVE":  append(append([]byte{}, file[:8]...), append([]byte("AVI "), file[12:]...)...),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Check(data)

			if err == nil {
				t.Error("accepted, want refused")
			}
		})
	}
}

func TestCheckCountsOnlyTheDataBytesATruncatedFileHolds(t *testing.T) {
	file := wavtest.Sine(1)

	info, err := Check(file[:len(file)-3200])

	if err != nil {
		t.Fatal(err)
	}
	if info.DataBytes != 28800 {
		t.Errorf("data bytes = %d, want the 28800 present", info.DataBytes)
	}
}

func TestCheckRecordingTimesATruncatedFileByTheBytesItHolds(t *testing.T) {
	file := wavtest.Sine(2.5)[:44+32000]

	if err := CheckRecording(file, 1); err != nil {
		t.Errorf("1 s: %v", err)
	}
	if err := CheckRecording(file, 2.5); err == nil {
		t.Error("2.5 s: accepted, want refused")
	}
}

func TestCheckRefusesAFormatChunkThatRunsPastTheEnd(t *testing.T) {
	file := wavtest.Sine(1)[:12+8+10]

	_, err := Check(file)

	if err == nil {
		t.Error("accepted, want refused")
	}
}

func TestCheckRefusesAFileWithNoData(t *testing.T) {
	file := wavtest.Sine(1)

	_, err := Check(file[:12+8+16])

	if err == nil {
		t.Error("accepted, want refused")
	}
}

func TestCheckRefusesDataBeforeFormat(t *testing.T) {
	file := wavtest.Encode(wavtest.Options{Seconds: 1, Leading: []wavtest.Chunk{{Tag: "data", Body: make([]byte, 32)}}})

	_, err := Check(file)

	if err == nil {
		t.Error("accepted, want refused")
	}
}

func TestCheckRefusesAShortFormatChunk(t *testing.T) {
	file := wavtest.Sine(1)
	binary.LittleEndian.PutUint32(file[16:], 12)

	_, err := Check(file)

	if err == nil {
		t.Error("accepted, want refused")
	}
}

func TestCheckSkipsOddSizedChunksBeforeFormat(t *testing.T) {
	file := wavtest.Encode(wavtest.Options{Seconds: 1, Leading: []wavtest.Chunk{
		{Tag: "LIST", Body: []byte("odd")},
		{Tag: "JUNK", Body: make([]byte, 5)},
	}})

	info, err := Check(file)

	if err != nil {
		t.Fatal(err)
	}
	if info.DataBytes != 32000 {
		t.Errorf("data bytes = %d, want 32000", info.DataBytes)
	}
}

func TestCheckRecordingMatchesItsDurationWithinATenthOfASecond(t *testing.T) {
	file := wavtest.Sine(2.5)

	for _, duration := range []float64{2.41, 2.5, 2.59} {
		if err := CheckRecording(file, duration); err != nil {
			t.Errorf("duration %v: %v", duration, err)
		}
	}
	for _, duration := range []float64{2.39, 2.61, 30} {
		if err := CheckRecording(file, duration); err == nil {
			t.Errorf("duration %v: accepted, want refused", duration)
		}
	}
}

func TestCheckRecordingRefusesAnotherFormat(t *testing.T) {
	err := CheckRecording(wavtest.Encode(wavtest.Options{Seconds: 1, Channels: 2}), 1)

	if err == nil {
		t.Error("accepted, want refused")
	}
}

func TestCheckConsentIsAtMost30Point5Seconds(t *testing.T) {
	if err := CheckConsent(wavtest.Sine(30.5)); err != nil {
		t.Errorf("30.5 s: %v", err)
	}
	if err := CheckConsent(wavtest.Sine(30.6)); err == nil {
		t.Error("30.6 s: accepted, want refused")
	}
}
