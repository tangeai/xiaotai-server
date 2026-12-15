package recognitionprovider

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"time"

	r "thing-connect/internal/recognition"
)

// MeasureAudio validates container framing (including full OggS page CRC-32 and
// OpusHead or RIFF/WAVE integrity) and measures exact decoded audio duration in
// milliseconds via ffprobe/ffmpeg without imposing a 10-minute duration cap.
func (c *Client) MeasureAudio(parent context.Context, file *os.File, f r.AudioFormatSpec) (int64, error) {
	for _, bin := range []string{"ffprobe", "ffmpeg"} {
		if _, err := exec.LookPath(bin); err != nil {
			return 0, r.ErrUnavailable
		}
	}
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	n, e := file.Seek(0, io.SeekEnd)
	if e != nil {
		return 0, e
	}
	header := make([]byte, 48)
	if _, e = file.ReadAt(header, 0); e != nil {
		return 0, r.ErrDamagedMedia
	}
	var expected int64
	switch f.Container {
	case "ogg":
		if string(header[:4]) != "OggS" || string(header[28:36]) != "OpusHead" || header[37] != 1 || binary.LittleEndian.Uint32(header[40:44]) != 16000 {
			return 0, r.ErrUnsupportedMedia
		}
		expected, e = oggSamples(file, header)
		if e != nil || expected < 1 {
			return 0, r.ErrDamagedMedia
		}
	case "wav":
		if string(header[:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
			return 0, r.ErrUnsupportedMedia
		}
		if int64(binary.LittleEndian.Uint32(header[4:8]))+8 != n {
			return 0, r.ErrDamagedMedia
		}
	default:
		return 0, r.ErrUnsupportedMedia
	}

	args := []string{"-v", "error", "-protocol_whitelist", "file", "-f", f.Container, "-i", file.Name()}
	probe := exec.CommandContext(ctx, "ffprobe", append(args, "-show_entries", "stream=codec_name,channels,sample_rate", "-of", "json")...)
	var info struct {
		Streams []struct {
			Codec    string `json:"codec_name"`
			Channels int    `json:"channels"`
			Rate     string `json:"sample_rate"`
		} `json:"streams"`
	}
	raw, e := probe.Output()
	if e != nil || json.Unmarshal(raw, &info) != nil || len(info.Streams) != 1 {
		return 0, r.ErrDamagedMedia
	}
	stream := info.Streams[0]
	if stream.Codec != f.Codec || stream.Channels != 1 || (f.Container == "wav" && stream.Rate != "16000") {
		return 0, r.ErrUnsupportedMedia
	}
	// Count decoded samples. Opus granules use a 48 kHz clock, including pre-skip.
	rate := int64(16000)
	if f.Container == "ogg" {
		rate = 48000
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", append([]string{"-nostdin", "-xerror"}, append(args, "-map", "0:a:0", "-f", "s16le", "pipe:1")...)...)
	out, e := cmd.StdoutPipe()
	if e != nil {
		return 0, e
	}
	if e = cmd.Start(); e != nil {
		return 0, e
	}
	count, e := io.Copy(io.Discard, out)
	if err := cmd.Wait(); err != nil || e != nil || count < 2 || count%2 != 0 || (expected > 0 && expected != count/2) {
		return 0, r.ErrDamagedMedia
	}
	return (count*500 + rate - 1) / rate, nil
}

// Ogg uses the non-reflected 0x04c11db7 CRC and a 48 kHz Opus granule clock.
// Reject holes, chained streams and corrupt pages even if a decoder conceals them.
var oggCRC = func() (table [256]uint32) {
	for i := range table {
		v := uint32(i) << 24
		for bit := 0; bit < 8; bit++ {
			if v&0x80000000 != 0 {
				v = v<<1 ^ 0x04c11db7
			} else {
				v <<= 1
			}
		}
		table[i] = v
	}
	return
}()

func oggSamples(file *os.File, h []byte) (int64, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	src := bufio.NewReader(file)
	page := make([]byte, 65307)
	le := binary.LittleEndian
	serial := le.Uint32(h[14:])
	for seq := uint32(0); ; seq++ {
		if _, err := io.ReadFull(src, page[:27]); err != nil || string(page[:4]) != "OggS" || page[4] != 0 || le.Uint32(page[14:]) != serial || le.Uint32(page[18:]) != seq {
			return 0, r.ErrDamagedMedia
		}
		end := 27 + int(page[26])
		if _, err := io.ReadFull(src, page[27:end]); err != nil {
			return 0, r.ErrDamagedMedia
		}
		n := end
		for _, length := range page[27:end] {
			n += int(length)
		}
		if _, err := io.ReadFull(src, page[end:n]); err != nil {
			return 0, r.ErrDamagedMedia
		}
		checksum := le.Uint32(page[22:])
		clear(page[22:26])
		var crc uint32
		for _, octet := range page[:n] {
			crc = crc<<8 ^ oggCRC[byte(crc>>24)^octet]
		}
		if crc != checksum {
			return 0, r.ErrDamagedMedia
		}
		if page[5]&4 != 0 {
			if _, err := src.ReadByte(); err != io.EOF {
				return 0, r.ErrDamagedMedia
			}
			return int64(le.Uint64(page[6:])) - int64(le.Uint16(h[38:])), nil
		}
	}
}
