package recognitionprovider

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/go-pdf/fpdf"
)

func isTrueTypeSFNT(tag []byte) bool {
	if len(tag) < 4 {
		return false
	}
	return (tag[0] == 0x00 && tag[1] == 0x01 && tag[2] == 0x00 && tag[3] == 0x00) ||
		string(tag[:4]) == "true"
}

// extractTrueTypeFont returns a standalone TrueType (.ttf) byte slice suitable
// for go-pdf/fpdf. If data is a TrueType Collection (.ttc, e.g. wqy-zenhei.ttc),
// the first TrueType-outline subfont is repackaged into a standalone TTF.
func extractTrueTypeFont(data []byte) ([]byte, error) {
	if len(data) < 12 {
		return nil, errors.New("font file too small")
	}
	if isTrueTypeSFNT(data[:4]) {
		return data, nil
	}
	if string(data[:4]) != "ttcf" {
		return nil, fmt.Errorf("unsupported font header %q (TrueType TTF/TTC required)", string(data[:4]))
	}
	numFonts := binary.BigEndian.Uint32(data[8:12])
	if numFonts == 0 || numFonts > 128 {
		return nil, fmt.Errorf("invalid TTC font count %d", numFonts)
	}
	tableListEnd := uint64(12) + uint64(numFonts)*4
	if tableListEnd > uint64(len(data)) {
		return nil, errors.New("truncated TTC offset table")
	}
	for i := uint32(0); i < numFonts; i++ {
		offPos := 12 + int(i)*4
		fontOffset := uint64(binary.BigEndian.Uint32(data[offPos : offPos+4]))
		if fontOffset+12 > uint64(len(data)) {
			continue
		}
		if !isTrueTypeSFNT(data[fontOffset : fontOffset+4]) {
			continue
		}
		return repackSFNT(data, fontOffset)
	}
	return nil, errors.New("TTC contains no TrueType-outline subfont (CFF/OTTO fonts are unsupported by fpdf)")
}

func repackSFNT(ttc []byte, fontOffset uint64) ([]byte, error) {
	numTables := int(binary.BigEndian.Uint16(ttc[fontOffset+4 : fontOffset+6]))
	if numTables == 0 || numTables > 256 {
		return nil, fmt.Errorf("invalid SFNT table count %d", numTables)
	}
	dirStart := fontOffset + 12
	dirSize := uint64(numTables) * 16
	if dirStart+dirSize > uint64(len(ttc)) {
		return nil, errors.New("truncated SFNT table directory")
	}
	type tableRec struct {
		tag      [4]byte
		checksum uint32
		origOff  uint64
		length   uint64
	}
	tables := make([]tableRec, numTables)
	totalSize := uint64(12) + dirSize
	for i := 0; i < numTables; i++ {
		recPos := dirStart + uint64(i)*16
		var rec tableRec
		copy(rec.tag[:], ttc[recPos:recPos+4])
		rec.checksum = binary.BigEndian.Uint32(ttc[recPos+4 : recPos+8])
		rec.origOff = uint64(binary.BigEndian.Uint32(ttc[recPos+8 : recPos+12]))
		rec.length = uint64(binary.BigEndian.Uint32(ttc[recPos+12 : recPos+16]))
		if rec.origOff+rec.length > uint64(len(ttc)) {
			return nil, fmt.Errorf("SFNT table %q out of bounds", string(rec.tag[:]))
		}
		tables[i] = rec
		padded := (rec.length + 3) &^ 3
		totalSize += padded
	}
	if totalSize > 64<<20 {
		return nil, errors.New("extracted TTF exceeds 64 MiB limit")
	}

	out := make([]byte, totalSize)
	copy(out[:12], ttc[fontOffset:fontOffset+12])
	dataCursor := uint64(12) + dirSize
	for i, rec := range tables {
		recPos := 12 + i*16
		copy(out[recPos:recPos+4], rec.tag[:])
		binary.BigEndian.PutUint32(out[recPos+4:recPos+8], rec.checksum)
		binary.BigEndian.PutUint32(out[recPos+8:recPos+12], uint32(dataCursor))
		binary.BigEndian.PutUint32(out[recPos+12:recPos+16], uint32(rec.length))
		copy(out[dataCursor:dataCursor+rec.length], ttc[rec.origOff:rec.origOff+rec.length])
		dataCursor += (rec.length + 3) &^ 3
	}
	return out, nil
}

func validateFPDFFont(ttf []byte) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("fpdf font parse panic: %v", r)
		}
	}()
	p := fpdf.New("P", "mm", "A4", "")
	p.AddUTF8FontFromBytes("cn", "", ttf)
	return p.Error()
}

func preparePDFFont(raw []byte) ([]byte, error) {
	ttf, err := extractTrueTypeFont(raw)
	if err != nil {
		return nil, err
	}
	if err := validateFPDFFont(ttf); err != nil {
		return nil, err
	}
	return ttf, nil
}

func loadConfiguredFont() []byte {
	candidates := []string{
		strings.TrimSpace(os.Getenv("RECOGNITION_FONT_TTF")),
		strings.TrimSpace(os.Getenv("RECORDER_FONT_TTF")),
		"/usr/share/fonts/truetype/noto/NotoSansSC-Regular.ttf",
		"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
		"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
		"/usr/share/fonts/truetype/arphic/uming.ttc",
		"/usr/share/fonts/truetype/arphic/ukai.ttc",
		"/usr/share/fonts/truetype/droid/DroidSansFallbackFull.ttf",
		"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
	}
	for _, p := range candidates {
		if p == "" {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil || len(data) == 0 {
			continue
		}
		ttf, err := preparePDFFont(data)
		if err != nil {
			slog.Warn("recognition pdf font candidate unsupported", "path", p, "err", err)
			continue
		}
		slog.Info("recognition pdf font loaded", "path", p, "bytes", len(ttf))
		return ttf
	}
	slog.Warn("recognition pdf font not found; PDF export unavailable")
	return nil
}
