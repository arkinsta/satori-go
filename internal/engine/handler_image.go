// SPDX-License-Identifier: MPL-2.0
// Derived from Satori's src/handler/image.ts.

package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

// This resolves images to data URIs, so the toolchain can process them. They're
// cached for the render.

const (
	imageAVIF = "image/avif"
	imageWEBP = "image/webp"
	imageAPNG = "image/apng"
	imagePNG  = "image/png"
	imageJPEG = "image/jpeg"
	imageGIF  = "image/gif"
	imageSVG  = "image/svg+xml"
)

// resolvedImage has an empty src when there's no image. Sizes are nil when
// unknown.
type resolvedImage struct {
	src           string
	width, height *float64
}

func newResolvedImage(src string, width, height float64) resolvedImage {
	return resolvedImage{src: src, width: &width, height: &height}
}

func isRasterType(typ string) bool {
	switch typ {
	case imagePNG, imageAPNG, imageJPEG, imageGIF, imageWEBP:
		return true
	}
	return false
}

// getRasterSize returns the size of an image from its header, like upstream, and
// checks how many pixels a decoder would allocate.
func getRasterSize(env *renderEnv, typ string, data []byte) (width, height float64) {
	var pixels int64
	switch typ {
	case imagePNG, imageAPNG:
		width, height, pixels = parsePNGSize(data)
	case imageGIF:
		width, height, pixels = parseGIFSize(data)
	case imageJPEG:
		width, height, pixels = parseJPEGSize(data)
	case imageWEBP:
		width, height, pixels = parseWebPSize(data)
	}
	if limit := env.limits.MaxImagePixels; limit > 0 && pixels > limit {
		abort(&LimitError{Limit: "MaxImagePixels", Max: limit})
	}
	return width, height
}

func parsePNGSize(data []byte) (width, height float64, pixels int64) {
	if len(data) < 24 {
		throw("Invalid PNG")
	}
	be := binary.BigEndian
	w, h := be.Uint32(data[16:]), be.Uint32(data[20:])
	pixels = math.MaxInt64
	// Larger sizes are invalid.
	if w <= math.MaxInt32 && h <= math.MaxInt32 {
		pixels = int64(w) * int64(h)
	}
	// Like upstream, only the lower half of the sizes is read.
	return float64(w & 0xffff), float64(h & 0xffff), pixels
}

func parseGIFSize(data []byte) (width, height float64, pixels int64) {
	if len(data) < 10 {
		throw("Invalid GIF")
	}
	size := func(i int) (int64, int64) {
		return int64(binary.LittleEndian.Uint16(data[i:])), int64(binary.LittleEndian.Uint16(data[i+2:]))
	}
	w, h := size(6)
	pixels = w * h

	// Frames can be larger than the image.
	colors := func(flags byte) int {
		if flags&0x80 == 0 {
			return 0
		}
		return 3 << (flags&7 + 1)
	}
	blocks := func(i int) int {
		for i < len(data) && data[i] != 0 {
			i += int(data[i]) + 1
		}
		return i + 1
	}
	if len(data) > 13 {
		for i := 13 + colors(data[10]); i < len(data); {
			switch data[i] {
			case 0x21:
				i = blocks(i + 2)
				continue
			case 0x2c:
				if i+10 <= len(data) {
					fw, fh := size(i + 5)
					pixels = max(pixels, fw*fh)
					i = blocks(i + 10 + colors(data[i+9]) + 1)
					continue
				}
			}
			break
		}
	}
	return float64(w), float64(h), pixels
}

func parseJPEGSize(data []byte) (width, height float64, pixels int64) {
	u16 := func(i int) int {
		if i+2 > len(data) {
			throw("Invalid JPEG")
		}
		return int(binary.BigEndian.Uint16(data[i:]))
	}
	// Skip magic bytes.
	for offset := 4; offset < len(data); {
		i := u16(offset)
		if i > len(data) || i+1+offset >= len(data) {
			break
		}
		if next := data[i+1+offset]; next == 0xc0 || next == 0xc1 || next == 0xc2 {
			w, h := u16(i+7+offset), u16(i+5+offset)
			return float64(w), float64(h), max(int64(w)*int64(h), jpegPixels(data))
		}
		offset += i + 2
	}
	throw("Invalid JPEG")
	return
}

// jpegPixels is the largest size of all frame headers that a decoder can find.
func jpegPixels(data []byte) (pixels int64) {
	for i := 2; i+1 < len(data); {
		if data[i] != 0xff {
			i++
			continue
		}
		marker := data[i+1]
		if marker == 0xff {
			i++
			continue
		}
		i += 2
		if marker <= 1 || marker >= 0xd0 && marker <= 0xd8 {
			continue
		}
		if marker == 0xd9 || marker == 0xda || i+2 > len(data) {
			break
		}
		if marker >= 0xc0 && marker <= 0xcf && marker != 0xc4 && marker != 0xc8 && marker != 0xcc && i+7 <= len(data) {
			h, w := binary.BigEndian.Uint16(data[i+3:]), binary.BigEndian.Uint16(data[i+5:])
			pixels = max(pixels, int64(w)*int64(h))
		}
		i += max(2, int(binary.BigEndian.Uint16(data[i:])))
	}
	return pixels
}

func parseWebPSize(data []byte) (width, height float64, pixels int64) {
	invalid := func(isInvalid bool) {
		if isInvalid {
			throw("Invalid WebP")
		}
	}
	le := binary.LittleEndian
	invalid(len(data) < 20 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP")
	containerEnd := int64(le.Uint32(data[4:])) + 8
	invalid(containerEnd < 20 || containerEnd > int64(len(data)))
	u24 := func(b []byte) int64 { return int64(b[0]) | int64(b[1])<<8 | int64(b[2])<<16 }

	found := false
	for offset := int64(12); offset+8 <= containerEnd; {
		size := int64(le.Uint32(data[offset+4:]))
		end := offset + 8 + size
		if end > containerEnd {
			// Chunks after the one with the size aren't checked upstream.
			invalid(!found)
			break
		}
		chunk := data[offset+8 : end]
		var w, h int64
		switch string(data[offset : offset+4]) {
		case "VP8 ":
			ok := size >= 10 && chunk[3] == 0x9d && chunk[4] == 0x01 && chunk[5] == 0x2a
			if ok {
				w, h = int64(le.Uint16(chunk[6:])&0x3fff), int64(le.Uint16(chunk[8:])&0x3fff)
			}
			invalid(!found && (w == 0 || h == 0))
		case "VP8L":
			ok := size >= 5 && chunk[0] == 0x2f
			invalid(!found && !ok)
			if ok {
				bits := le.Uint32(chunk[1:])
				w, h = int64(bits&0x3fff)+1, int64(bits>>14&0x3fff)+1
			}
		case "VP8X":
			invalid(!found && size < 10)
			if size >= 10 {
				w, h = u24(chunk[4:])+1, u24(chunk[7:])+1
			}
		case "ANMF":
			if size >= 12 {
				pixels = max(pixels, (u24(chunk[6:])+1)*(u24(chunk[9:])+1))
			}
		}
		if w > 0 && h > 0 {
			if !found {
				width, height, found = float64(w), float64(h), true
			}
			pixels = max(pixels, w*h)
		}
		offset = end + size%2
	}
	invalid(!found)
	return width, height, pixels
}

var (
	svgTagRegexp     = regexp.MustCompile(`(?i)<svg[^>]*>`)
	svgViewBoxRegexp = regexp.MustCompile(`viewBox=['"]([^'"]+)['"]`)
	svgWidthRegexp   = regexp.MustCompile(`[` + treeSpaceClass + `]width=['"](\d+(?:\.\d+)?|\.\d+)(?:px)?['"]`)
	svgHeightRegexp  = regexp.MustCompile(`[` + treeSpaceClass + `]height=['"](\d+(?:\.\d+)?|\.\d+)(?:px)?['"]`)
)

// hasIntrinsicSize is whether an image has a size. An SVG without `width` and
// `height` only has a ratio from its `viewBox`, so CSS sizes it to fit
// backgrounds.
func hasIntrinsicSize(src string) bool {
	if !strings.HasPrefix(src, "data:"+imageSVG) {
		return true
	}
	header, body, ok := strings.Cut(src, ",")
	if !ok {
		return true
	}
	var data string
	if strings.HasSuffix(header, ";base64") {
		decoded, ok := decodeBase64(body)
		if !ok {
			return true
		}
		data = string(decoded)
	} else if data, ok = decodeURIComponent(body); !ok {
		return true
	}
	tag := svgTagRegexp.FindString(data)
	return tag == "" || svgWidthRegexp.MatchString(tag) || svgHeightRegexp.MatchString(tag)
}

// decodeBase64 is atob().
func decodeBase64(s string) ([]byte, bool) {
	if strings.ContainsAny(s, " \t\n\f\r") {
		s = strings.NewReplacer(" ", "", "\t", "", "\n", "", "\f", "", "\r", "").Replace(s)
	}
	if len(s)%4 == 0 {
		for i := 0; i < 2; i++ {
			s = strings.TrimSuffix(s, "=")
		}
	}
	data, err := base64.RawStdEncoding.DecodeString(s)
	return data, err == nil
}

// decodeURIComponent is false if the text is malformed.
func decodeURIComponent(s string) (string, bool) {
	if !strings.Contains(s, "%") {
		return s, true
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b = append(b, s[i])
			continue
		}
		if i+2 >= len(s) {
			return "", false
		}
		hi, lo := svgHexDigit(s[i+1]), svgHexDigit(s[i+2])
		if hi < 0 || lo < 0 {
			return "", false
		}
		b = append(b, byte(hi<<4|lo))
		i += 2
	}
	return string(b), utf8.Valid(b)
}

// imageShorten shortens a source for messages.
func imageShorten(src string) string {
	const most = 500
	if len(src) <= most {
		return src
	}
	return strings.ToValidUTF8(src[:most], "") + "…"
}

// parseSvgImageSize returns the size of an SVG, which is nil where its viewBox is
// incomplete.
func parseSvgImageSize(src, data string) (width, height *float64) {
	tag := svgTagRegexp.FindString(data)
	if tag == "" {
		throw("Failed to parse SVG from %s", imageShorten(src))
	}
	number := func(re *regexp.Regexp) (float64, bool) {
		m := re.FindStringSubmatch(tag)
		if m == nil {
			return 0, false
		}
		return toNumber(m[1]), true
	}
	w, hasWidth := number(svgWidthRegexp)
	h, hasHeight := number(svgHeightRegexp)
	viewBox := svgViewBoxRegexp.FindStringSubmatch(tag)
	if viewBox == nil && (!hasWidth || !hasHeight) {
		throw(`Failed to parse SVG from %s: missing "viewBox"`, imageShorten(src))
	}
	if hasWidth && hasHeight {
		return &w, &h
	}
	box := parseViewBox(viewBox[1])
	boxWidth, boxHeight := imageViewBoxSize(box)
	ratio := boxWidth / boxHeight
	switch {
	case hasWidth:
		return &w, ptr(w / ratio)
	case hasHeight:
		return ptr(h * ratio), &h
	}
	if len(box) > 2 {
		width = &boxWidth
	}
	if len(box) > 3 {
		height = &boxHeight
	}
	return width, height
}

func imageViewBoxSize(viewBox []float64) (width, height float64) {
	width, height = math.NaN(), math.NaN()
	if len(viewBox) > 2 {
		width = viewBox[2]
	}
	if len(viewBox) > 3 {
		height = viewBox[3]
	}
	return width, height
}

// resolveSVGImage sanitizes an SVG. original is a data URI of it to keep when it's
// harmless, or "".
func resolveSVGImage(env *renderEnv, src string, data []byte, original string) resolvedImage {
	checkSVGSize(env, len(data))
	width, height := parseSvgImageSize(src, string(data))
	safe, changed, err := sanitizeSVG(env, data, 0)
	if err != nil {
		throw("Failed to parse SVG from %s: %s", imageShorten(src), err.Error())
	}
	if changed {
		imageWarn(env, "svg-sanitized", "Unsafe content was removed from the SVG image %s", src)
	}
	if changed || original == "" {
		original = svgDataURI(safe)
	}
	return resolvedImage{src: original, width: width, height: height}
}

func imageWarn(env *renderEnv, code, format, src string, args ...any) {
	if env.warn != nil {
		if len(src) > 200 {
			src = strings.ToValidUTF8(src[:200], "") + "…"
		}
		env.warn(Warning{Code: code, Message: fmt.Sprintf(format, append([]any{src}, args...)...)})
	}
}

// resolveImageBytes resolves the bytes of an image, whose type is detected.
func resolveImageBytes(env *renderEnv, src string, data []byte, responseType string) resolvedImage {
	typ := detectContentType(data)
	switch {
	case typ == imageSVG:
		return resolveSVGImage(env, src, bytes.TrimPrefix(data, []byte("\ufeff")), "")
	case isRasterType(typ):
		width, height := getRasterSize(env, typ, data)
		return newResolvedImage("data:"+typ+";base64,"+base64.StdEncoding.EncodeToString(data), width, height)
	}
	detail := ""
	if typ == "" {
		typ = "unknown"
		if responseType != "" {
			detail = `. The server sent Content-Type "` + imageShorten(responseType) + `", which is not an image format Satori can decode.`
		}
	}
	throw("Unsupported image type: %s%s", typ, detail)
	return resolvedImage{}
}

func checkImageBytes(env *renderEnv, size int) {
	if limit := env.limits.MaxImageBytes; limit > 0 && int64(size) > limit {
		abort(&LimitError{Limit: "MaxImageBytes", Max: limit})
	}
}

// resolveImageData resolves a string or []byte source, through env.fetch for URLs
// and env.images as the cache, and enforces the image limits.
func resolveImageData(env *renderEnv, src any) resolvedImage {
	var key string
	data, isBytes := src.([]byte)
	if isBytes {
		if len(data) > 0 {
			// The tree keeps the bytes, so their address identifies them.
			key = fmt.Sprintf("\x00%p:%d", &data[0], len(data))
		}
	} else {
		if !truthy(src) {
			throw("Image source is not provided.")
		}
		s, ok := src.(string)
		if !ok {
			throw("Image source must be a string or bytes.")
		}
		if n := len(s); s[0] == '"' && s[n-1] == '"' || s[0] == '\'' && s[n-1] == '\'' {
			s = s[1:max(1, n-1)]
		}
		// Throw error if the image source is not an absolute URL.
		if !strings.HasPrefix(s, "http") && !strings.HasPrefix(s, "data:") {
			throw("Image source must be an absolute URL: %s", imageShorten(s))
		}
		key = s
	}
	if cached, ok := env.images[key]; ok {
		return cached
	}
	env.tick()
	if limit := env.limits.MaxImages; limit > 0 && len(env.images) >= limit {
		abort(&LimitError{Limit: "MaxImages", Max: int64(limit)})
	}

	var image resolvedImage
	switch {
	case isBytes:
		checkImageBytes(env, len(data))
		image = resolveImageBytes(env, "the image", data, "")
	case strings.HasPrefix(key, "data:"):
		image = resolveDataURI(env, key)
	default:
		image = fetchImage(env, key)
	}
	if env.images == nil {
		env.images = map[string]resolvedImage{}
	}
	env.images[key] = image
	return image
}

// The data is what follows.
var dataURIRegexp = regexp.MustCompile(`^data:([a-z/+]+)(?:;[^;=]+=[^;=]+)*?(?:;([^;,]+))?,`)

func resolveDataURI(env *renderEnv, src string) resolvedImage {
	// Encodings only make data larger, but the size of base64 is known.
	header, body, _ := strings.Cut(src, ",")
	if strings.HasSuffix(strings.ToLower(header), "base64") {
		checkImageBytes(env, len(body)/4*3-2)
	} else {
		checkImageBytes(env, len(body)/3)
	}

	m := dataURIRegexp.FindStringSubmatchIndex(src)
	encoding, typ := "", ""
	var text string
	if m != nil {
		typ = src[m[2]:m[3]]
		if m[4] >= 0 {
			encoding = src[m[4]:m[5]]
		}
		text = src[m[1]:]
	}
	isBase64 := encoding == "base64"
	var data []byte
	if isBase64 {
		var ok bool
		if data, ok = decodeBase64(text); !ok {
			throw("The string to be decoded is not correctly encoded.")
		}
		checkImageBytes(env, len(data))
	}

	switch {
	case typ == imageSVG:
		original := ""
		if isBase64 {
			// What the parameters declare must not change how it's read.
			if d, ok := parseDataURL(src); ok && d.plain {
				original = src
			}
		} else {
			decoded, ok := decodeURIComponent(text)
			if !ok {
				throw("URI malformed")
			}
			data = []byte(decoded)
			checkImageBytes(env, len(data))
		}
		return resolveSVGImage(env, src, data, original)
	case isBase64:
		// The declared type isn't trusted.
		detected := detectContentType(data)
		isPNG := func(typ string) bool { return typ == imagePNG || typ == imageAPNG }
		if detected == typ && isRasterType(typ) || isPNG(detected) && isPNG(typ) {
			width, height := getRasterSize(env, typ, data)
			return newResolvedImage(src, width, height)
		}
		if detected == "" && isRasterType(typ) {
			// It may have a better error.
			getRasterSize(env, typ, data)
		}
		return resolveImageBytes(env, src, data, "")
	}

	// Upstream passes these on without a size, whatever they are.
	d, ok := parseDataURL(src)
	if !ok {
		throw("Unsupported image type: unknown")
	}
	checkImageBytes(env, len(d.data))
	detected := detectContentType(d.data)
	if d.mime == imageSVG || !isRasterType(detected) {
		if d.mime == imageSVG {
			return resolveSVGImage(env, src, d.data, "")
		}
		return resolveImageBytes(env, src, d.data, "")
	}
	image := resolveImageBytes(env, src, d.data, "")
	imageWarn(env, "image-size-unknown", "Image data URI resolved without size: %s", src)
	if d.mime == detected {
		image.src = src
	}
	return resolvedImage{src: image.src}
}

func isSVGContentType(contentType string) bool {
	typ, _, _ := strings.Cut(contentType, ";")
	typ = strings.ToLower(strings.TrimSpace(typ))
	return typ == imageSVG || typ == "application/svg+xml"
}

// fetchImage loads a remote image. If that fails, there's no image, and a warning.
func fetchImage(env *renderEnv, url string) (image resolvedImage) {
	if env.fetch == nil {
		throw("`fetch` is required to be polyfilled to load images.")
	}
	ctx := env.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	data, contentType, err := env.fetch(ctx, url)
	if err == nil {
		checkImageBytes(env, len(data))
		err = tryCatch(func() {
			// The declared type isn't trusted when it's something else.
			if isSVGContentType(contentType) && !isRasterType(detectContentType(data)) {
				if err := tryCatch(func() {
					image = resolveSVGImage(env, url, bytes.TrimPrefix(data, []byte("\ufeff")), "")
				}); err != nil {
					throw("Failed to parse SVG image: %s", err.Error())
				}
				return
			}
			image = resolveImageBytes(env, url, data, contentType)
		})
	}
	if err == nil {
		return image
	}
	if cause := context.Cause(ctx); cause != nil {
		abort(cause)
	}
	// Limits end the render, and blocked URLs must fail closed to the caller.
	if limit := (*LimitError)(nil); errors.As(err, &limit) {
		abort(err)
	}
	if strings.Contains(err.Error(), "SSRF protection") {
		throwErr(err)
	}
	imageWarn(env, "image-load-failed", "Can't load image %s: %s", url, err.Error())
	return resolvedImage{}
}

// detectContentType inspects the first few bytes to determine if they match the
// "magic number" of known file signatures. It returns "" for unknown types.
// https://en.wikipedia.org/wiki/List_of_file_signatures
func detectContentType(data []byte) string {
	has := func(prefix string) bool { return bytes.HasPrefix(data, []byte(prefix)) }
	at := func(i int, s string) bool { return len(data) >= i+len(s) && string(data[i:i+len(s)]) == s }
	switch {
	case has("\xff\xd8\xff"):
		return imageJPEG
	case has("\x89PNG\r\n\x1a\n"):
		if detectAPNG(data) {
			return imageAPNG
		}
		return imagePNG
	case has("GIF8"):
		return imageGIF
	case has("RIFF") && at(8, "WEBP"):
		return imageWEBP
	case has("<?xml"):
		return imageSVG
	case at(4, "ftypavif"):
		return imageAVIF
	}
	// Upstream only detects SVGs that start with an XML declaration.
	start := bytes.TrimLeft(bytes.TrimPrefix(data[:min(len(data), 1024)], []byte("\ufeff")), " \t\r\n")
	for _, prefix := range [...]string{"<svg", "<?xml", "<!DOCTYPE svg"} {
		if bytes.HasPrefix(start, []byte(prefix)) {
			return imageSVG
		}
	}
	return ""
}

func detectAPNG(data []byte) bool {
	for offset := int64(8); offset+8 <= int64(len(data)); {
		length := int64(binary.BigEndian.Uint32(data[offset:]))
		switch string(data[offset+4 : offset+8]) {
		case "acTL":
			return true
		case "IEND":
			return false
		}
		offset += 12 + length
	}
	return false
}
