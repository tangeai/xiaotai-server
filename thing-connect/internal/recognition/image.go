package recognition

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"strings"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// Platform-wide image limits. Scheme limits may only be stricter than these.
const (
	MaxImageBatchFiles           = 16
	DefaultImageBatchFiles       = 9
	MaxImageFileBytes      int64 = 10 << 20
	DefaultImageFileBytes  int64 = 4 << 20
	DefaultImageBatchBytes int64 = MaxBatchMediaBytes
	MinImageDimension            = 16
	MaxImageDimension            = 8192
	MaxImagePixels               = 36_000_000
	// ImageLongSideLimit is the longest edge kept verbatim; larger images are scaled down.
	ImageLongSideLimit = 4096

	ContainerJPEG = "jpeg"
	ContainerPNG  = "png"
	ContainerWebP = "webp"
)

// ImageMeta describes one validated image.
type ImageMeta struct {
	Container string `json:"container"`
	MimeType  string `json:"mime_type"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

// ImageExt returns the lowercase file extension used in object keys.
func ImageExt(container string) string {
	if container == ContainerJPEG {
		return "jpg"
	}
	return container
}

// ImageMime returns the media type for a supported container.
func ImageMime(container string) string {
	switch container {
	case ContainerJPEG:
		return "image/jpeg"
	case ContainerPNG:
		return "image/png"
	case ContainerWebP:
		return "image/webp"
	}
	return ""
}

// ValidImageContainer reports whether container is a supported image container.
func ValidImageContainer(container string) bool { return ImageMime(container) != "" }

// imageInfo is the result of structural inspection.
type imageInfo struct {
	ImageMeta
	Orientation int // EXIF orientation 1..8; 1 when absent
	HasAlpha    bool
}

func checkDimensions(w, h int) error {
	if w < MinImageDimension || h < MinImageDimension || w > MaxImageDimension || h > MaxImageDimension || int64(w)*int64(h) > MaxImagePixels {
		return fmt.Errorf("%w: 图片尺寸 %dx%d 超出允许范围", ErrDamagedMedia, w, h)
	}
	return nil
}

// SniffImageContainer identifies the container from magic bytes only,
// ignoring file names and client-supplied content types.
func SniffImageContainer(b []byte) (string, bool) {
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return ContainerJPEG, true
	case len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}):
		return ContainerPNG, true
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return ContainerWebP, true
	}
	return "", false
}

func inspectImage(b []byte) (imageInfo, error) {
	container, ok := SniffImageContainer(b)
	if !ok {
		return imageInfo{}, ErrUnsupportedMedia
	}
	switch container {
	case ContainerJPEG:
		return inspectJPEG(b)
	case ContainerPNG:
		return inspectPNG(b)
	default:
		return inspectWebP(b)
	}
}

// InspectImage validates magic number, dimensions, decompression-bomb limits
// and structural completeness without decoding pixels.
func InspectImage(b []byte) (ImageMeta, error) {
	info, err := inspectImage(b)
	return info.ImageMeta, err
}

// ---- EXIF ----

// exifOrientation extracts the Orientation tag (1..8) from a TIFF structure,
// optionally prefixed by "Exif\x00\x00". It returns 1 when absent or malformed.
func exifOrientation(b []byte) int {
	b = bytes.TrimPrefix(b, []byte("Exif\x00\x00"))
	if len(b) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(b[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(b[2:4]) != 42 {
		return 1
	}
	off := int(bo.Uint32(b[4:8]))
	if off < 8 || off+2 > len(b) {
		return 1
	}
	n := int(bo.Uint16(b[off : off+2]))
	for i := 0; i < n; i++ {
		e := off + 2 + i*12
		if e+12 > len(b) {
			return 1
		}
		if bo.Uint16(b[e:e+2]) == 0x0112 && bo.Uint16(b[e+2:e+4]) == 3 {
			if v := int(bo.Uint16(b[e+8 : e+10])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// ---- JPEG ----

type jpegSeg struct {
	marker byte
	data   []byte // complete segment including 0xFF marker and length
}

type jpegParsed struct {
	info    imageInfo
	segs    []jpegSeg // header segments before the first SOS
	scanOff int       // offset of the first SOS marker
}

func parseJPEG(b []byte) (jpegParsed, error) {
	var p jpegParsed
	p.info.Container, p.info.MimeType, p.info.Orientation = ContainerJPEG, "image/jpeg", 1
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return p, ErrDamagedMedia
	}
	// Truncation check: the stream must end with EOI (trailing zero padding allowed).
	end := len(b)
	for end > 2 && b[end-1] == 0x00 {
		end--
	}
	if end < 4 || b[end-2] != 0xFF || b[end-1] != 0xD9 {
		return p, fmt.Errorf("%w: JPEG 缺少结束标记，文件可能被截断", ErrDamagedMedia)
	}
	sawSOF := false
	for i := 2; ; {
		for i < len(b) && b[i] == 0xFF && i+1 < len(b) && b[i+1] == 0xFF {
			i++
		}
		if i+1 >= len(b) || b[i] != 0xFF {
			return p, ErrDamagedMedia
		}
		m := b[i+1]
		switch {
		case m == 0x01 || (m >= 0xD0 && m <= 0xD7):
			i += 2
			continue
		case m == 0xD8:
			return p, ErrDamagedMedia
		case m == 0xD9:
			return p, ErrDamagedMedia // EOI before any scan
		}
		if i+4 > len(b) {
			return p, ErrDamagedMedia
		}
		n := int(binary.BigEndian.Uint16(b[i+2 : i+4]))
		if n < 2 || i+2+n > len(b) {
			return p, ErrDamagedMedia
		}
		seg := b[i : i+2+n]
		if m == 0xDA {
			if !sawSOF {
				return p, ErrDamagedMedia
			}
			p.scanOff = i
			return p, nil
		}
		if m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC {
			if n < 8 {
				return p, ErrDamagedMedia
			}
			if m != 0xC0 && m != 0xC1 && m != 0xC2 {
				return p, fmt.Errorf("%w: 不支持的 JPEG 编码方式", ErrUnsupportedMedia)
			}
			h := int(binary.BigEndian.Uint16(seg[5:7]))
			w := int(binary.BigEndian.Uint16(seg[7:9]))
			if err := checkDimensions(w, h); err != nil {
				return p, err
			}
			p.info.Width, p.info.Height = w, h
			sawSOF = true
		}
		if m == 0xE1 && n > 8 && bytes.HasPrefix(seg[4:], []byte("Exif\x00\x00")) {
			p.info.Orientation = exifOrientation(seg[4:])
		}
		p.segs = append(p.segs, jpegSeg{marker: m, data: seg})
		i += 2 + n
	}
}

func inspectJPEG(b []byte) (imageInfo, error) {
	p, err := parseJPEG(b)
	return p.info, err
}

// keepJPEGSegment retains only segments needed to render pixels: JFIF, ICC
// profile and Adobe colour transform. EXIF/XMP/IPTC/comments are dropped.
func keepJPEGSegment(s jpegSeg) bool {
	switch {
	case s.marker == 0xE0:
		return bytes.HasPrefix(s.data[4:], []byte("JFIF\x00"))
	case s.marker == 0xEE:
		return true
	case s.marker == 0xE2:
		return bytes.HasPrefix(s.data[4:], []byte("ICC_PROFILE\x00"))
	case s.marker >= 0xE1 && s.marker <= 0xEF, s.marker == 0xFE:
		return false
	}
	return true
}

func stripJPEG(b []byte, p jpegParsed) []byte {
	out := make([]byte, 0, len(b))
	out = append(out, 0xFF, 0xD8)
	for _, s := range p.segs {
		if keepJPEGSegment(s) {
			out = append(out, s.data...)
		}
	}
	return append(out, b[p.scanOff:]...)
}

// ---- PNG ----

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}

type pngChunk struct {
	typ  string
	data []byte
	raw  []byte // length + type + data + crc
}

func parsePNG(b []byte) (imageInfo, []pngChunk, error) {
	info := imageInfo{ImageMeta: ImageMeta{Container: ContainerPNG, MimeType: "image/png"}, Orientation: 1}
	var chunks []pngChunk
	off := 8
	sawIHDR, sawIDAT, sawIEND := false, false, false
	for off < len(b) {
		if sawIEND {
			return info, nil, fmt.Errorf("%w: PNG 结束块后存在多余数据", ErrDamagedMedia)
		}
		if off+12 > len(b) {
			return info, nil, fmt.Errorf("%w: PNG 数据块被截断", ErrDamagedMedia)
		}
		n := int(binary.BigEndian.Uint32(b[off : off+4]))
		if n < 0 || n > len(b)-off-12 {
			return info, nil, fmt.Errorf("%w: PNG 数据块被截断", ErrDamagedMedia)
		}
		typ := string(b[off+4 : off+8])
		data := b[off+8 : off+8+n]
		if crc32.ChecksumIEEE(b[off+4:off+8+n]) != binary.BigEndian.Uint32(b[off+8+n:off+12+n]) {
			return info, nil, fmt.Errorf("%w: PNG 校验失败", ErrDamagedMedia)
		}
		if len(chunks) == 0 && typ != "IHDR" {
			return info, nil, ErrDamagedMedia
		}
		switch typ {
		case "IHDR":
			if sawIHDR || n != 13 {
				return info, nil, ErrDamagedMedia
			}
			sawIHDR = true
			w := int(binary.BigEndian.Uint32(data[0:4]))
			h := int(binary.BigEndian.Uint32(data[4:8]))
			if err := checkDimensions(w, h); err != nil {
				return info, nil, err
			}
			info.Width, info.Height = w, h
			ct := data[9]
			info.HasAlpha = ct == 4 || ct == 6
		case "IDAT":
			sawIDAT = true
		case "tRNS":
			info.HasAlpha = true
		case "eXIf":
			info.Orientation = exifOrientation(data)
		case "IEND":
			sawIEND = true
		}
		chunks = append(chunks, pngChunk{typ: typ, data: data, raw: b[off : off+12+n]})
		off += 12 + n
	}
	if !sawIHDR || !sawIDAT || !sawIEND {
		return info, nil, fmt.Errorf("%w: PNG 结构不完整", ErrDamagedMedia)
	}
	return info, chunks, nil
}

func inspectPNG(b []byte) (imageInfo, error) {
	info, _, err := parsePNG(b)
	return info, err
}

func keepPNGChunk(typ string) bool {
	switch typ {
	case "IHDR", "PLTE", "IDAT", "IEND", "tRNS", "gAMA", "cHRM", "sRGB", "iCCP", "sBIT", "bKGD", "pHYs", "acTL", "fcTL", "fdAT":
		return true
	}
	return false
}

func stripPNG(chunks []pngChunk) []byte {
	var out bytes.Buffer
	out.Write(pngSignature)
	for _, c := range chunks {
		if keepPNGChunk(c.typ) {
			out.Write(c.raw)
		}
	}
	return out.Bytes()
}

// ---- WebP ----

type webpChunk struct {
	fourcc string
	data   []byte
}

func parseWebP(b []byte) (imageInfo, []webpChunk, error) {
	info := imageInfo{ImageMeta: ImageMeta{Container: ContainerWebP, MimeType: "image/webp"}, Orientation: 1}
	if len(b) < 20 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return info, nil, ErrDamagedMedia
	}
	riff := int(binary.LittleEndian.Uint32(b[4:8]))
	if riff+8 != len(b) && riff+9 != len(b) {
		return info, nil, fmt.Errorf("%w: WebP 长度与声明不一致，文件可能被截断", ErrDamagedMedia)
	}
	var chunks []webpChunk
	off := 12
	for off < len(b) {
		if off+8 > len(b) {
			return info, nil, ErrDamagedMedia
		}
		n := int(binary.LittleEndian.Uint32(b[off+4 : off+8]))
		if n < 0 || n > len(b)-off-8 {
			return info, nil, fmt.Errorf("%w: WebP 数据块被截断", ErrDamagedMedia)
		}
		chunks = append(chunks, webpChunk{fourcc: string(b[off : off+4]), data: b[off+8 : off+8+n]})
		off += 8 + n + n%2
	}
	if len(chunks) == 0 {
		return info, nil, ErrDamagedMedia
	}
	hasImage := false
	for _, c := range chunks {
		switch c.fourcc {
		case "ANIM", "ANMF":
			return info, nil, fmt.Errorf("%w: 不支持动画 WebP", ErrUnsupportedMedia)
		case "VP8 ":
			hasImage = true
		case "VP8L":
			hasImage = true
			if len(c.data) >= 5 && c.data[0] == 0x2F && binary.LittleEndian.Uint32(c.data[1:5])>>28&1 == 1 {
				info.HasAlpha = true
			}
		case "VP8X":
			if len(c.data) < 10 {
				return info, nil, ErrDamagedMedia
			}
			if c.data[0]&0x02 != 0 {
				return info, nil, fmt.Errorf("%w: 不支持动画 WebP", ErrUnsupportedMedia)
			}
			info.HasAlpha = c.data[0]&0x10 != 0
		case "EXIF":
			info.Orientation = exifOrientation(c.data)
		}
	}
	if !hasImage {
		return info, nil, fmt.Errorf("%w: WebP 缺少图像数据", ErrDamagedMedia)
	}
	cfg, err := webp.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return info, nil, fmt.Errorf("%w: WebP 头部无法解析", ErrDamagedMedia)
	}
	if err := checkDimensions(cfg.Width, cfg.Height); err != nil {
		return info, nil, err
	}
	info.Width, info.Height = cfg.Width, cfg.Height
	return info, chunks, nil
}

func inspectWebP(b []byte) (imageInfo, error) {
	info, _, err := parseWebP(b)
	return info, err
}

func stripWebP(chunks []webpChunk) []byte {
	var body bytes.Buffer
	body.WriteString("WEBP")
	for _, c := range chunks {
		if c.fourcc == "EXIF" || c.fourcc == "XMP " {
			continue
		}
		data := c.data
		if c.fourcc == "VP8X" {
			data = append([]byte(nil), c.data...)
			data[0] &^= 0x08 | 0x04 // clear EXIF and XMP presence flags
		}
		body.WriteString(c.fourcc)
		var l [4]byte
		binary.LittleEndian.PutUint32(l[:], uint32(len(data)))
		body.Write(l[:])
		body.Write(data)
		if len(data)%2 == 1 {
			body.WriteByte(0)
		}
	}
	var out bytes.Buffer
	out.WriteString("RIFF")
	var l [4]byte
	binary.LittleEndian.PutUint32(l[:], uint32(body.Len()))
	out.Write(l[:])
	out.Write(body.Bytes())
	return out.Bytes()
}

// ---- transform (orientation / long-side limit) ----

// imageTransformSlots bounds concurrent full decodes so a burst of oversized
// uploads cannot exhaust memory.
var imageTransformSlots = make(chan struct{}, 2)

func needsTransform(info imageInfo) bool {
	return info.Orientation > 1 || info.Width > ImageLongSideLimit || info.Height > ImageLongSideLimit
}

// orient applies an EXIF orientation (2..8) producing an upright image.
func orient(src image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch o {
			case 2:
				nx, ny = w-1-x, y
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				nx, ny = x, h-1-y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			}
			dst.Set(nx, ny, color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)))
		}
	}
	return dst
}

func scaleDown(src image.Image, limit int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= limit && h <= limit {
		return src
	}
	var nw, nh int
	if w >= h {
		nw, nh = limit, max(1, h*limit/w)
	} else {
		nw, nh = max(1, w*limit/h), limit
	}
	dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Src, nil)
	return dst
}

// transformImage decodes, orients, scales and re-encodes. WebP has no pure Go
// encoder in the standard library, so transformed WebP is stored as PNG when it
// has transparency and JPEG otherwise.
func transformImage(b []byte, info imageInfo) ([]byte, ImageMeta, error) {
	imageTransformSlots <- struct{}{}
	defer func() { <-imageTransformSlots }()
	var (
		img image.Image
		err error
	)
	switch info.Container {
	case ContainerJPEG:
		img, err = jpeg.Decode(bytes.NewReader(b))
	case ContainerPNG:
		img, err = png.Decode(bytes.NewReader(b))
	default:
		img, err = webp.Decode(bytes.NewReader(b))
	}
	if err != nil {
		return nil, ImageMeta{}, fmt.Errorf("%w: 图片无法解码", ErrDamagedMedia)
	}
	img = orient(img, info.Orientation)
	img = scaleDown(img, ImageLongSideLimit)
	container := info.Container
	if container == ContainerWebP {
		container = ContainerJPEG
		if info.HasAlpha {
			container = ContainerPNG
		}
	}
	var out bytes.Buffer
	if container == ContainerPNG {
		err = (&png.Encoder{CompressionLevel: png.DefaultCompression}).Encode(&out, img)
	} else {
		err = jpeg.Encode(&out, flattenOnWhite(img), &jpeg.Options{Quality: 92})
	}
	if err != nil {
		return nil, ImageMeta{}, ErrUnavailable
	}
	bounds := img.Bounds()
	return out.Bytes(), ImageMeta{Container: container, MimeType: ImageMime(container), Width: bounds.Dx(), Height: bounds.Dy()}, nil
}

// flattenOnWhite removes alpha before JPEG encoding so transparent areas do not turn black.
func flattenOnWhite(src image.Image) image.Image {
	b := src.Bounds()
	if op, ok := src.(interface{ Opaque() bool }); ok && op.Opaque() {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, xdraw.Src)
	xdraw.Draw(dst, dst.Bounds(), src, b.Min, xdraw.Over)
	return dst
}

// SanitizedImage is a validated, metadata-free image stored in a temp file.
type SanitizedImage struct {
	ImageMeta
	Path        string
	Bytes       int64
	SHA256      string // hash of the stored (sanitized) bytes
	Transformed bool   // re-encoded because of orientation or long-side limits
}

// Release removes the temporary file.
func (s *SanitizedImage) Release() {
	if s != nil && s.Path != "" {
		_ = os.Remove(s.Path)
		s.Path = ""
	}
}

// SanitizeImageBytes validates b and returns metadata-free bytes. EXIF, XMP,
// IPTC, comments and GPS are always removed. Pixels are re-encoded only when an
// orientation tag other than "normal" is present or the long side exceeds
// ImageLongSideLimit; otherwise the original compressed stream is preserved.
func SanitizeImageBytes(b []byte) ([]byte, ImageMeta, bool, error) {
	container, ok := SniffImageContainer(b)
	if !ok {
		return nil, ImageMeta{}, false, ErrUnsupportedMedia
	}
	var (
		info   imageInfo
		jp     jpegParsed
		pc     []pngChunk
		wc     []webpChunk
		err    error
		stripd []byte
	)
	switch container {
	case ContainerJPEG:
		jp, err = parseJPEG(b)
		info = jp.info
	case ContainerPNG:
		info, pc, err = parsePNG(b)
	default:
		info, wc, err = parseWebP(b)
	}
	if err != nil {
		return nil, ImageMeta{}, false, err
	}
	if needsTransform(info) {
		out, meta, err := transformImage(b, info)
		return out, meta, true, err
	}
	switch container {
	case ContainerJPEG:
		stripd = stripJPEG(b, jp)
	case ContainerPNG:
		stripd = stripPNG(pc)
	default:
		stripd = stripWebP(wc)
	}
	return stripd, info.ImageMeta, false, nil
}

// SanitizeImageFile reads at most MaxImageFileBytes from src, sanitizes it and
// writes the result to a new temp file.
func SanitizeImageFile(src io.Reader, size int64) (*SanitizedImage, error) {
	if size <= 0 || size > MaxImageFileBytes {
		return nil, ErrTooLarge
	}
	b, err := io.ReadAll(io.LimitReader(src, size+1))
	if err != nil {
		return nil, ErrInvalid
	}
	if int64(len(b)) != size {
		return nil, ErrInvalid
	}
	out, meta, transformed, err := SanitizeImageBytes(b)
	if err != nil {
		return nil, err
	}
	// The stripped stream must itself remain a valid image of the same container.
	if _, verr := inspectImage(out); verr != nil {
		return nil, fmt.Errorf("%w: 清理元数据后图片无效", ErrDamagedMedia)
	}
	tmp, err := os.CreateTemp("", "recognition-image-*")
	if err != nil {
		return nil, ErrUnavailable
	}
	if _, err := tmp.Write(out); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return nil, ErrUnavailable
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return nil, ErrUnavailable
	}
	sum := sha256.Sum256(out)
	return &SanitizedImage{ImageMeta: meta, Path: tmp.Name(), Bytes: int64(len(out)), SHA256: hex.EncodeToString(sum[:]), Transformed: transformed}, nil
}

// RawImage is one uploaded image before sanitization: the raw bytes live in a
// temp file owned by the caller.
type RawImage struct {
	File   *os.File
	Bytes  int64
	SHA256 string // hash of the raw uploaded bytes
}

// ImageUpload is one accepted image ready for object storage.
type ImageUpload struct {
	SanitizedImage
	Seq          int
	RawSHA256    string
	RawBytes     int64
	RawContainer string // container of the raw upload (fingerprint input)
}

// ImageBatchFingerprint is the idempotency key of an upload: it covers the
// ordered raw upload hashes, so a retry of identical bytes always matches while
// any added, removed, reordered or replaced image conflicts.
func ImageBatchFingerprint(items []ImageUpload) string {
	var b strings.Builder
	b.WriteString("image_batch_v1\n")
	for i, it := range items {
		fmt.Fprintf(&b, "%02d:%s:%s\n", i+1, it.RawContainer, it.RawSHA256)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// PrepareImageUploads validates every raw image against the platform limits
// and sanitizes it. On error all temp files created so far are removed.
func PrepareImageUploads(raws []RawImage) ([]ImageUpload, error) {
	if len(raws) < 1 {
		return nil, ErrInvalid
	}
	if len(raws) > MaxImageBatchFiles {
		return nil, ErrInvalid
	}
	var total int64
	out := make([]ImageUpload, 0, len(raws))
	release := func() {
		for i := range out {
			out[i].SanitizedImage.Release()
		}
	}
	for i, raw := range raws {
		if raw.File == nil || raw.Bytes <= 0 {
			release()
			return nil, ErrInvalid
		}
		if raw.Bytes > MaxImageFileBytes {
			release()
			return nil, ErrTooLarge
		}
		total += raw.Bytes
		if total > MaxBatchMediaBytes {
			release()
			return nil, ErrTooLarge
		}
		if _, err := raw.File.Seek(0, io.SeekStart); err != nil {
			release()
			return nil, ErrUnavailable
		}
		head := make([]byte, 12)
		n, _ := io.ReadFull(raw.File, head)
		container, _ := SniffImageContainer(head[:n])
		if _, err := raw.File.Seek(0, io.SeekStart); err != nil {
			release()
			return nil, ErrUnavailable
		}
		s, err := SanitizeImageFile(raw.File, raw.Bytes)
		if err != nil {
			release()
			if errors.Is(err, ErrDamagedMedia) || errors.Is(err, ErrUnsupportedMedia) || errors.Is(err, ErrTooLarge) || errors.Is(err, ErrUnavailable) {
				return nil, err
			}
			return nil, ErrDamagedMedia
		}
		out = append(out, ImageUpload{SanitizedImage: *s, Seq: i + 1, RawSHA256: raw.SHA256, RawBytes: raw.Bytes, RawContainer: container})
	}
	return out, nil
}

// ReleaseImageUploads removes the temp files of every upload.
func ReleaseImageUploads(items []ImageUpload) {
	for i := range items {
		items[i].SanitizedImage.Release()
	}
}
