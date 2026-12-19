package recognition

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"testing"
)

const (
	testWebPLossy    = "UklGRo4AAABXRUJQVlA4IIIAAABQBQCdASogABgAPpE8mEg/I6KhN/qoA+ASCWoAnTKEcDegW4AIeGC8txKcmdkhmQYZFGAA/vkovZrjBeKL6RhCEH/wRusiblEcDWRYxTAvPB8+6/prQ6TY0PwMwCetihnfMrsU3rJVFLFvo8JQ/7owwr7D5o0DWP3I9qH1UTgxEgAA"
	testWebPLossless = "UklGRh4AAABXRUJQVlA4TBEAAAAvH8AFEAdQ5CrUo4CBiOh/AAA="
	testWebPExif     = "UklGRuoAAABXRUJQVlA4WAoAAAAMAAAAHwAAFwAAVlA4IIIAAABQBQCdASogABgAPpE8mEg/I6KhN/qoA+ASCWoAnTKEcDegW4AIeGC8txKcmdkhmQYZFGAA/vkovZrjBeKL6RhCEH/wRusiblEcDWRYxTAvPB8+6/prQ6TY0PwMwCetihnfMrsU3rJVFLFvo8JQ/7owwr7D5o0DWP3I9qH1UTgxEgAARVhJRiAAAABFeGlmAABNTQAqAAAACAABARIAAwAAAAEABgAAAAAAAFhNUCAaAAAAPHg6eG1wbWV0YT5ncHM8L3g6eG1wbWV0YT4="
)

func webpFixture(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func gradient(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 255 / w), uint8(y * 255 / h), 90, 255})
		}
	}
	return img
}

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, gradient(w, h), &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// exifSegment builds an APP1 Exif segment holding an Orientation tag and a GPS-like marker string.
func exifSegment(orientation uint16) []byte {
	tiff := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, byte(orientation >> 8), byte(orientation), 0, 0, 0, 0, 0, 0}
	payload := append([]byte("Exif\x00\x00"), tiff...)
	payload = append(payload, []byte("GPSLatitude=31.2304N")...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	return append(seg, payload...)
}

func withExif(b []byte, orientation uint16) []byte {
	out := append([]byte{}, b[:2]...)
	out = append(out, exifSegment(orientation)...)
	com := []byte{0xFF, 0xFE, 0, 0}
	text := []byte("camera-serial-12345")
	binary.BigEndian.PutUint16(com[2:], uint16(len(text)+2))
	out = append(out, com...)
	out = append(out, text...)
	return append(out, b[2:]...)
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, gradient(w, h)); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func pngChunkRaw(typ string, data []byte) []byte {
	out := make([]byte, 8, 12+len(data))
	binary.BigEndian.PutUint32(out, uint32(len(data)))
	copy(out[4:], typ)
	out = append(out, data...)
	var crc [4]byte
	binary.BigEndian.PutUint32(crc[:], crc32.ChecksumIEEE(out[4:]))
	return append(out, crc[:]...)
}

func pngWithText(b []byte) []byte {
	// insert a tEXt chunk right after IHDR (8 signature + 25 IHDR bytes)
	out := append([]byte{}, b[:33]...)
	out = append(out, pngChunkRaw("tEXt", []byte("GPS\x0031.23,121.47"))...)
	return append(out, b[33:]...)
}

func TestSniffRejectsFakeExtensionsAndOtherFormats(t *testing.T) {
	for name, data := range map[string][]byte{
		"svg":  []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"gif":  []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"),
		"text": []byte("hello world, definitely not an image"),
		"bmp":  []byte("BM\x00\x00\x00\x00"),
		"pdf":  []byte("%PDF-1.4"),
		"heic": []byte("\x00\x00\x00\x18ftypheic"),
	} {
		if _, err := InspectImage(data); !errors.Is(err, ErrUnsupportedMedia) {
			t.Errorf("%s: want ErrUnsupportedMedia, got %v", name, err)
		}
	}
}

func TestInspectAcceptsSupportedContainers(t *testing.T) {
	cases := map[string]struct {
		data      []byte
		container string
		w, h      int
	}{
		"jpeg":      {jpegBytes(t, 64, 48), ContainerJPEG, 64, 48},
		"png":       {pngBytes(t, 40, 30), ContainerPNG, 40, 30},
		"webp":      {webpFixture(t, testWebPLossy), ContainerWebP, 32, 24},
		"webp-vp8l": {webpFixture(t, testWebPLossless), ContainerWebP, 32, 24},
	}
	for name, c := range cases {
		m, err := InspectImage(c.data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if m.Container != c.container || m.Width != c.w || m.Height != c.h || m.MimeType != ImageMime(c.container) {
			t.Errorf("%s: unexpected meta %+v", name, m)
		}
	}
}

func TestInspectRejectsTruncatedAndCorruptImages(t *testing.T) {
	j := jpegBytes(t, 64, 48)
	p := pngBytes(t, 40, 30)
	w := webpFixture(t, testWebPLossy)
	corruptPNG := append([]byte{}, p...)
	corruptPNG[len(corruptPNG)-20] ^= 0xFF // damage inside IDAT/IEND area so CRC fails
	for name, data := range map[string][]byte{
		"jpeg-cut":      j[:len(j)/2],
		"jpeg-no-eoi":   j[:len(j)-2],
		"png-cut":       p[:len(p)-30],
		"png-no-iend":   p[:len(p)-12],
		"png-crc":       corruptPNG,
		"webp-cut":      w[:len(w)-10],
		"webp-riff-len": append(append([]byte{}, w...), 0, 0, 0, 0),
		"jpeg-header":   j[:8],
	} {
		if _, err := InspectImage(data); !errors.Is(err, ErrDamagedMedia) {
			t.Errorf("%s: want ErrDamagedMedia, got %v", name, err)
		}
	}
}

func TestInspectRejectsDecompressionBombDimensions(t *testing.T) {
	// PNG header claiming 20000x20000 with a structurally valid chunk list.
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 20000)
	binary.BigEndian.PutUint32(ihdr[4:], 20000)
	ihdr[8], ihdr[9] = 8, 2
	bomb := append([]byte{}, pngSignature...)
	bomb = append(bomb, pngChunkRaw("IHDR", ihdr)...)
	bomb = append(bomb, pngChunkRaw("IDAT", []byte{0x78, 0x9c, 0x63, 0, 0, 0, 2, 0, 1})...)
	bomb = append(bomb, pngChunkRaw("IEND", nil)...)
	if _, err := InspectImage(bomb); !errors.Is(err, ErrDamagedMedia) {
		t.Fatalf("png bomb: %v", err)
	}
	// 8000x8000 = 64MP is within the edge cap but over the pixel budget.
	binary.BigEndian.PutUint32(ihdr[0:], 8000)
	binary.BigEndian.PutUint32(ihdr[4:], 8000)
	mp := append([]byte{}, pngSignature...)
	mp = append(mp, pngChunkRaw("IHDR", ihdr)...)
	mp = append(mp, pngChunkRaw("IDAT", []byte{0x78, 0x9c, 0x63, 0, 0, 0, 2, 0, 1})...)
	mp = append(mp, pngChunkRaw("IEND", nil)...)
	if _, err := InspectImage(mp); !errors.Is(err, ErrDamagedMedia) {
		t.Fatalf("png pixel budget: %v", err)
	}
	// JPEG whose SOF claims 30000x30000.
	j := jpegBytes(t, 64, 48)
	for i := 0; i+9 < len(j); i++ {
		if j[i] == 0xFF && j[i+1] == 0xC0 {
			binary.BigEndian.PutUint16(j[i+5:], 30000)
			binary.BigEndian.PutUint16(j[i+7:], 30000)
			break
		}
	}
	if _, err := InspectImage(j); !errors.Is(err, ErrDamagedMedia) {
		t.Fatalf("jpeg bomb: %v", err)
	}
	// Too small.
	if _, err := InspectImage(jpegBytes(t, 8, 8)); !errors.Is(err, ErrDamagedMedia) {
		t.Fatalf("tiny jpeg: %v", err)
	}
}

func TestSanitizeStripsExifAndKeepsPixelsWhenOrientationNormal(t *testing.T) {
	src := withExif(jpegBytes(t, 64, 48), 1)
	if !bytes.Contains(src, []byte("GPSLatitude")) || !bytes.Contains(src, []byte("camera-serial")) {
		t.Fatal("fixture should contain metadata")
	}
	out, meta, transformed, err := SanitizeImageBytes(src)
	if err != nil {
		t.Fatal(err)
	}
	if transformed {
		t.Fatal("normal orientation and small size must not be re-encoded")
	}
	if bytes.Contains(out, []byte("GPSLatitude")) || bytes.Contains(out, []byte("camera-serial")) || bytes.Contains(out, []byte("Exif")) {
		t.Fatal("metadata must be stripped")
	}
	if meta.Width != 64 || meta.Height != 48 {
		t.Fatalf("size changed: %+v", meta)
	}
	// Compressed scan data is preserved byte for byte.
	orig := jpegBytes(t, 64, 48)
	sos := bytes.Index(orig, []byte{0xFF, 0xDA})
	if !bytes.HasSuffix(out, orig[sos:]) {
		t.Fatal("scan data should be preserved")
	}
	if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
		t.Fatalf("sanitized jpeg must decode: %v", err)
	}
}

func TestSanitizeRotatesNonNormalOrientation(t *testing.T) {
	out, meta, transformed, err := SanitizeImageBytes(withExif(jpegBytes(t, 64, 32), 6))
	if err != nil || !transformed {
		t.Fatalf("transformed=%v err=%v", transformed, err)
	}
	if meta.Width != 32 || meta.Height != 64 {
		t.Fatalf("orientation 6 should swap dimensions, got %+v", meta)
	}
	if bytes.Contains(out, []byte("GPSLatitude")) || bytes.Contains(out, []byte("Exif")) {
		t.Fatal("re-encoded image must not carry metadata")
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil || img.Bounds().Dx() != 32 || img.Bounds().Dy() != 64 {
		t.Fatalf("decode: %v %v", err, img)
	}
}

func TestSanitizeScalesDownOversizedLongSide(t *testing.T) {
	out, meta, transformed, err := SanitizeImageBytes(jpegBytes(t, 5000, 40))
	if err != nil || !transformed {
		t.Fatalf("transformed=%v err=%v", transformed, err)
	}
	if meta.Width != ImageLongSideLimit || meta.Height < 30 || meta.Height > 40 {
		t.Fatalf("unexpected scaled size %+v", meta)
	}
	if m, err := InspectImage(out); err != nil || m.Width != meta.Width {
		t.Fatalf("result must be valid: %+v %v", m, err)
	}
}

func TestSanitizePNGStripsTextChunks(t *testing.T) {
	src := pngWithText(pngBytes(t, 40, 30))
	if !bytes.Contains(src, []byte("tEXt")) {
		t.Fatal("fixture should contain tEXt")
	}
	out, meta, transformed, err := SanitizeImageBytes(src)
	if err != nil || transformed {
		t.Fatalf("transformed=%v err=%v", transformed, err)
	}
	if bytes.Contains(out, []byte("tEXt")) || bytes.Contains(out, []byte("31.23")) {
		t.Fatal("text chunks must be stripped")
	}
	if _, err := png.Decode(bytes.NewReader(out)); err != nil || meta.Width != 40 {
		t.Fatalf("decode: %v %+v", err, meta)
	}
}

func TestSanitizeWebPStripsExifXmpAndRotates(t *testing.T) {
	src := webpFixture(t, testWebPExif)
	if !bytes.Contains(src, []byte("EXIF")) || !bytes.Contains(src, []byte("XMP ")) {
		t.Fatal("fixture should contain metadata chunks")
	}
	info, err := inspectImage(src)
	if err != nil || info.Orientation != 6 {
		t.Fatalf("orientation parse: %+v %v", info, err)
	}
	out, meta, transformed, err := SanitizeImageBytes(src)
	if err != nil || !transformed {
		t.Fatalf("webp with orientation 6 is re-encoded: transformed=%v err=%v", transformed, err)
	}
	if meta.Container != ContainerJPEG || meta.Width != 24 || meta.Height != 32 {
		t.Fatalf("rotated meta: %+v", meta)
	}
	if bytes.Contains(out, []byte("gps")) {
		t.Fatal("metadata leaked")
	}
	// Plain WebP keeps its pixels and just loses metadata chunks.
	plain, meta2, tr2, err := SanitizeImageBytes(webpFixture(t, testWebPLossy))
	if err != nil || tr2 || meta2.Container != ContainerWebP {
		t.Fatalf("plain webp: %+v %v %v", meta2, tr2, err)
	}
	if _, err := InspectImage(plain); err != nil {
		t.Fatal(err)
	}
	// Metadata chunks removed from a normal-orientation VP8X file.
	vp8x := append([]byte{}, webpFixture(t, testWebPExif)...)
	_, chunks, err := parseWebP(vp8x)
	if err != nil {
		t.Fatal(err)
	}
	stripped := stripWebP(chunks)
	if bytes.Contains(stripped, []byte("EXIF")) || bytes.Contains(stripped, []byte("XMP ")) {
		t.Fatal("stripWebP left metadata")
	}
	si, serr := inspectImage(stripped)
	if serr != nil {
		t.Fatalf("stripped webp invalid: %v", serr)
	}
	if si.Orientation != 1 {
		t.Fatal("orientation should be gone")
	}
}

func TestSanitizeWebPAlphaStaysPNGWhenTransformed(t *testing.T) {
	src := webpFixture(t, testWebPLossless)
	info, err := inspectImage(src)
	if err != nil {
		t.Fatal(err)
	}
	info.Orientation = 3
	out, meta, err := transformImage(src, info)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Container != ContainerPNG {
		t.Fatalf("alpha webp should become png, got %+v", meta)
	}
	if _, err := png.Decode(bytes.NewReader(out)); err != nil {
		t.Fatal(err)
	}
}

func TestPrepareImageUploadsEnforcesLimitsAndCleansUp(t *testing.T) {
	mk := func(b []byte) RawImage {
		f, err := os.CreateTemp(t.TempDir(), "raw-*")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(b); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return RawImage{File: f, Bytes: int64(len(b)), SHA256: "raw-" + string(rune('a'+len(b)%20))}
	}
	good := withExif(jpegBytes(t, 64, 48), 1)
	ups, err := PrepareImageUploads([]RawImage{mk(good), mk(pngBytes(t, 40, 30)), mk(webpFixture(t, testWebPLossy))})
	if err != nil {
		t.Fatal(err)
	}
	if len(ups) != 3 || ups[0].Seq != 1 || ups[2].Seq != 3 || ups[0].Container != ContainerJPEG || ups[2].Container != ContainerWebP {
		t.Fatalf("unexpected uploads: %+v", ups)
	}
	paths := []string{ups[0].Path, ups[1].Path, ups[2].Path}
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
	fp := ImageBatchFingerprint(ups)
	swapped := []ImageUpload{ups[1], ups[0], ups[2]}
	if fp == ImageBatchFingerprint(swapped) || fp != ImageBatchFingerprint(ups) {
		t.Fatal("fingerprint must be order sensitive and stable")
	}
	ReleaseImageUploads(ups)
	for _, p := range paths {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("temp file not removed: %s", p)
		}
	}
	// A bad third image rejects the whole batch and leaves no temp files behind.
	before, _ := os.ReadDir(os.TempDir())
	if _, err := PrepareImageUploads([]RawImage{mk(good), mk(pngBytes(t, 40, 30)), mk([]byte("<svg/>"))}); !errors.Is(err, ErrUnsupportedMedia) {
		t.Fatalf("want unsupported, got %v", err)
	}
	after, _ := os.ReadDir(os.TempDir())
	if countPrefix(after, "recognition-image-") > countPrefix(before, "recognition-image-") {
		t.Fatal("failed batch leaked sanitized temp files")
	}
	if _, err := PrepareImageUploads(nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty batch: %v", err)
	}
	many := make([]RawImage, MaxImageBatchFiles+1)
	for i := range many {
		many[i] = mk(good)
	}
	if _, err := PrepareImageUploads(many); !errors.Is(err, ErrInvalid) {
		t.Fatalf("over hard cap: %v", err)
	}
}

func TestInspectImageRejectsTrailingDataAfterJPEGEOI(t *testing.T) {
	good := jpegBytes(t, 32, 24)
	if _, err := InspectImage(good); err != nil {
		t.Fatalf("baseline jpeg invalid: %v", err)
	}
	withTrailing := append(append([]byte(nil), good...), []byte("trailing-payload-after-eoi")...)
	if _, err := InspectImage(withTrailing); !errors.Is(err, ErrDamagedMedia) {
		t.Fatalf("expected ErrDamagedMedia for trailing bytes after JPEG EOI, got %v", err)
	}
}

func countPrefix(entries []os.DirEntry, prefix string) int {
	n := 0
	for _, e := range entries {
		if len(e.Name()) >= len(prefix) && e.Name()[:len(prefix)] == prefix {
			n++
		}
	}
	return n
}
