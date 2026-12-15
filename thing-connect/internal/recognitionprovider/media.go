package recognitionprovider

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"os"

	r "thing-connect/internal/recognition"
)

// MeasureAudio validates container framing and computes exact audio duration in
// milliseconds in pure Go without spawning external ffmpeg/ffprobe processes.
//
// Supported formats:
//   - WAV: RIFF/WAVE PCM s16le, 16 kHz, mono.
//   - Ogg Opus: OggS page sequence/serial/CRC-32, OpusHead/OpusTags headers,
//     and RFC 6716 Opus TOC frame-duration accounting against final granule position.
func (c *Client) MeasureAudio(ctx context.Context, file *os.File, f r.AudioFormatSpec) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	size, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if size < 44 {
		return 0, r.ErrDamagedMedia
	}
	switch f.Container {
	case "wav":
		if f.Codec != "pcm_s16le" {
			return 0, r.ErrUnsupportedMedia
		}
		return measureWAV(ctx, file, size)
	case "ogg":
		if f.Codec != "opus" {
			return 0, r.ErrUnsupportedMedia
		}
		return measureOggOpus(ctx, file)
	default:
		return 0, r.ErrUnsupportedMedia
	}
}

func measureWAV(ctx context.Context, file *os.File, fileSize int64) (int64, error) {
	var riff [12]byte
	if _, err := file.ReadAt(riff[:], 0); err != nil {
		return 0, r.ErrDamagedMedia
	}
	if string(riff[0:4]) != "RIFF" || string(riff[8:12]) != "WAVE" {
		return 0, r.ErrUnsupportedMedia
	}
	declared := int64(binary.LittleEndian.Uint32(riff[4:8])) + 8
	if declared != fileSize {
		return 0, r.ErrDamagedMedia
	}

	var (
		hasFmt   bool
		hasData  bool
		dataSize int64
		offset   int64 = 12
		hdr      [8]byte
		fmtBuf   [16]byte
	)
	for offset < fileSize {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if fileSize-offset < 8 {
			return 0, r.ErrDamagedMedia
		}
		if _, err := file.ReadAt(hdr[:], offset); err != nil {
			return 0, r.ErrDamagedMedia
		}
		chunkID := string(hdr[0:4])
		chunkSize := int64(binary.LittleEndian.Uint32(hdr[4:8]))
		payloadStart := offset + 8
		if chunkSize < 0 || payloadStart+chunkSize > fileSize {
			return 0, r.ErrDamagedMedia
		}
		switch chunkID {
		case "fmt ":
			if chunkSize < 16 {
				return 0, r.ErrDamagedMedia
			}
			if _, err := file.ReadAt(fmtBuf[:], payloadStart); err != nil {
				return 0, r.ErrDamagedMedia
			}
			audioFormat := binary.LittleEndian.Uint16(fmtBuf[0:2])
			channels := binary.LittleEndian.Uint16(fmtBuf[2:4])
			sampleRate := binary.LittleEndian.Uint32(fmtBuf[4:8])
			byteRate := binary.LittleEndian.Uint32(fmtBuf[8:12])
			blockAlign := binary.LittleEndian.Uint16(fmtBuf[12:14])
			bitsPerSample := binary.LittleEndian.Uint16(fmtBuf[14:16])
			if audioFormat != 1 || channels != 1 || sampleRate != 16000 || bitsPerSample != 16 {
				return 0, r.ErrUnsupportedMedia
			}
			if blockAlign != 2 || byteRate != 32000 {
				return 0, r.ErrDamagedMedia
			}
			hasFmt = true
		case "data":
			if hasData {
				return 0, r.ErrDamagedMedia
			}
			hasData = true
			dataSize = chunkSize
		}
		// RIFF chunks are padded to an even byte boundary.
		advance := chunkSize
		if advance%2 == 1 {
			if payloadStart+advance == fileSize {
				// Tolerate missing trailing pad byte at EOF.
				offset = fileSize
				break
			}
			advance++
		}
		offset = payloadStart + advance
	}
	if !hasFmt || !hasData || dataSize < 2 || dataSize%2 != 0 {
		return 0, r.ErrDamagedMedia
	}
	// 16000 Hz, 16-bit mono PCM: 2 bytes/sample => (samples*1000 + 15999)/16000 == (dataSize*500 + 15999)/16000.
	return (dataSize*500 + 16000 - 1) / 16000, nil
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

// opusConfigFrameSamples maps the 5-bit Opus TOC config (0..31) to frame duration
// in 48 kHz samples per RFC 6716 Section 3.1.
var opusConfigFrameSamples = [32]uint64{
	480, 960, 1920, 2880, // 0..3:   SILK NB  10, 20, 40, 60 ms
	480, 960, 1920, 2880, // 4..7:   SILK MB  10, 20, 40, 60 ms
	480, 960, 1920, 2880, // 8..11:  SILK WB  10, 20, 40, 60 ms
	480, 960, //             12..13: Hybrid SWB 10, 20 ms
	480, 960, //             14..15: Hybrid FB  10, 20 ms
	120, 240, 480, 960, //   16..19: CELT NB   2.5, 5, 10, 20 ms
	120, 240, 480, 960, //   20..23: CELT WB   2.5, 5, 10, 20 ms
	120, 240, 480, 960, //   24..27: CELT SWB  2.5, 5, 10, 20 ms
	120, 240, 480, 960, //   28..31: CELT FB   2.5, 5, 10, 20 ms
}

// opusPacketSamples returns the 48 kHz sample count carried by an Opus packet
// according to RFC 6716 Section 3.1-3.2.
func opusPacketSamples(pkt []byte) (uint64, bool) {
	if len(pkt) == 0 {
		return 0, false
	}
	toc := pkt[0]
	frameSamples := opusConfigFrameSamples[toc>>3]
	switch toc & 0x03 {
	case 0:
		return frameSamples, true
	case 1, 2:
		return frameSamples * 2, true
	case 3:
		if len(pkt) < 2 {
			return 0, false
		}
		frameCount := uint64(pkt[1] & 0x3f)
		total := frameSamples * frameCount
		// RFC 6716 Section 3.2.5: frame count 1..48, total duration <= 120 ms (5760 samples).
		if frameCount == 0 || frameCount > 48 || total > 5760 {
			return 0, false
		}
		return total, true
	default:
		return 0, false
	}
}

func measureOggOpus(ctx context.Context, file *os.File) (int64, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	src := bufio.NewReaderSize(file, 64<<10)
	page := make([]byte, 65307)
	le := binary.LittleEndian

	var (
		serial            uint32
		preSkip           uint64
		packetIndex       int
		pendingPkt        []byte
		totalAudioSamples uint64
		lastPageSamples   uint64
	)

	handlePacket := func(pkt []byte) (uint64, error) {
		idx := packetIndex
		packetIndex++
		switch idx {
		case 0:
			// RFC 7845 Section 5.1: OpusHead identification header.
			if len(pkt) < 19 || string(pkt[0:8]) != "OpusHead" {
				return 0, r.ErrUnsupportedMedia
			}
			version := pkt[8]
			channels := pkt[9]
			preSkip = uint64(le.Uint16(pkt[10:12]))
			inputRate := le.Uint32(pkt[12:16])
			mappingFamily := pkt[18]
			if version&0xf0 != 0 || channels != 1 || inputRate != 16000 || mappingFamily != 0 {
				return 0, r.ErrUnsupportedMedia
			}
			return 0, nil
		case 1:
			// RFC 7845 Section 5.2: OpusTags comment header.
			if len(pkt) < 8 || string(pkt[0:8]) != "OpusTags" {
				return 0, r.ErrDamagedMedia
			}
			return 0, nil
		default:
			samples, ok := opusPacketSamples(pkt)
			if !ok {
				return 0, r.ErrDamagedMedia
			}
			return samples, nil
		}
	}

	for seq := uint32(0); ; seq++ {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if _, err := io.ReadFull(src, page[:27]); err != nil {
			return 0, r.ErrDamagedMedia
		}
		if string(page[:4]) != "OggS" {
			if seq == 0 {
				return 0, r.ErrUnsupportedMedia
			}
			return 0, r.ErrDamagedMedia
		}
		if page[4] != 0 {
			return 0, r.ErrDamagedMedia
		}
		headerType := page[5]
		if seq == 0 {
			if headerType&0x02 == 0 {
				return 0, r.ErrDamagedMedia
			}
			serial = le.Uint32(page[14:18])
		} else {
			if headerType&0x02 != 0 || le.Uint32(page[14:18]) != serial {
				return 0, r.ErrDamagedMedia
			}
		}
		if le.Uint32(page[18:22]) != seq {
			return 0, r.ErrDamagedMedia
		}
		// Continuation flag must match whether a packet is currently open.
		isContinuation := headerType&0x01 != 0
		if isContinuation != (len(pendingPkt) > 0) {
			return 0, r.ErrDamagedMedia
		}

		segCount := int(page[26])
		headerEnd := 27 + segCount
		if _, err := io.ReadFull(src, page[27:headerEnd]); err != nil {
			return 0, r.ErrDamagedMedia
		}
		pageLen := headerEnd
		for _, segLen := range page[27:headerEnd] {
			pageLen += int(segLen)
		}
		if _, err := io.ReadFull(src, page[headerEnd:pageLen]); err != nil {
			return 0, r.ErrDamagedMedia
		}

		// Verify page CRC-32 with checksum field zeroed.
		checksum := le.Uint32(page[22:26])
		clear(page[22:26])
		var crc uint32
		for _, octet := range page[:pageLen] {
			crc = crc<<8 ^ oggCRC[byte(crc>>24)^octet]
		}
		if crc != checksum {
			return 0, r.ErrDamagedMedia
		}

		// Reassemble packets from segment lacing table.
		payloadPos := headerEnd
		var pageSamples uint64
		for i := 0; i < segCount; i++ {
			segLen := int(page[27+i])
			seg := page[payloadPos : payloadPos+segLen]
			payloadPos += segLen
			if len(pendingPkt) == 0 && segLen < 255 {
				samples, err := handlePacket(seg)
				if err != nil {
					return 0, err
				}
				pageSamples += samples
				continue
			}
			if len(pendingPkt)+segLen > 1<<20 {
				return 0, r.ErrDamagedMedia
			}
			pendingPkt = append(pendingPkt, seg...)
			if segLen < 255 {
				samples, err := handlePacket(pendingPkt)
				pendingPkt = pendingPkt[:0]
				if err != nil {
					return 0, err
				}
				pageSamples += samples
			}
		}
		totalAudioSamples += pageSamples
		if pageSamples > 0 {
			lastPageSamples = pageSamples
		}

		// End of stream page.
		if headerType&0x04 != 0 {
			if len(pendingPkt) > 0 {
				return 0, r.ErrDamagedMedia
			}
			if _, err := src.ReadByte(); err != io.EOF {
				return 0, r.ErrDamagedMedia
			}
			if packetIndex < 3 || totalAudioSamples <= preSkip {
				return 0, r.ErrDamagedMedia
			}
			granule := le.Uint64(page[6:14])
			if granule == ^uint64(0) || granule <= preSkip || granule > totalAudioSamples {
				return 0, r.ErrDamagedMedia
			}
			// Per RFC 7845 Section 4, end-trimming on the final page can discard at most
			// the samples carried by the final audio page.
			if totalAudioSamples-granule > lastPageSamples {
				return 0, r.ErrDamagedMedia
			}
			effectiveSamples := granule - preSkip
			return int64((effectiveSamples*1000 + 48000 - 1) / 48000), nil
		}
	}
}
