package traffic

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"io"
	"net/http"
	"strings"

	"github.com/andybalholm/brotli"
)

// decodeBody undoes a single Content-Encoding layer (gzip, deflate or br) and
// returns at most limit decoded bytes. The proxy records bodies as they crossed
// the wire, so a compressed body has to be decoded before its text can be
// indexed or matched. ok is false when the body is not encoded, the encoding is
// unsupported or stacked, or nothing decodes. A truncated or corrupt stream
// yields what decoded before the error. The output is bounded because the body
// comes from the target.
func decodeBody(header http.Header, body []byte, limit int) (out []byte, ok bool) {
	if len(body) == 0 {
		return nil, false
	}
	return decodeBodyReader(header, bytes.NewReader(body), limit)
}

// HTTP deflate is zlib (RFC 9110); some servers send a raw deflate stream.
// RFC 1950 defines the zlib header. Peek because zlib.NewReader consumes bytes
// on failure, preventing a stream retry as raw flate.
func newDeflateReader(r io.Reader) (io.Reader, error) {
	br := bufio.NewReader(r)
	prefix, _ := br.Peek(2)
	if len(prefix) == 2 && prefix[0]&0x0f == 8 && prefix[0]>>4 <= 7 &&
		prefix[1]&0x20 == 0 && (uint16(prefix[0])<<8|uint16(prefix[1]))%31 == 0 {
		return zlib.NewReader(br)
	}
	return flate.NewReader(br), nil
}

// decodeBodyReader is decodeBody's streaming form. Callers that do not already
// own a bounded byte slice must bound body separately.
func decodeBodyReader(header http.Header, body io.Reader, limit int) (out []byte, ok bool) {
	enc := strings.ToLower(strings.TrimSpace(header.Get("Content-Encoding")))
	if enc == "" || enc == "identity" || strings.Contains(enc, ",") {
		return nil, false
	}
	var zr io.Reader
	switch enc {
	case "gzip", "x-gzip":
		gz, err := gzip.NewReader(body)
		if err != nil {
			return nil, false
		}
		zr = gz
	case "deflate":
		z, err := newDeflateReader(body)
		if err != nil {
			return nil, false
		}
		zr = z
	case "br":
		zr = brotli.NewReader(body)
	default:
		return nil, false
	}
	out, err := io.ReadAll(io.LimitReader(zr, int64(limit)))
	if err != nil && len(out) == 0 {
		return nil, false
	}
	return out, true
}

// indexBodySniffing is indexBody for text whose encoding header may be missing or
// wrong, which is what a HAR written by another tool can carry.
func indexBodySniffing(header http.Header, body []byte) (text string, ok bool) {
	ct := header.Get("Content-Type")
	if isBinaryBody(ct, nil) {
		return "", false
	}
	decoded, ok := decodeBodySniffing(header, body, maxIndexBody)
	if !ok {
		return "", false
	}
	if isBinaryBody(ct, decoded) {
		return "", true
	}
	return string(decoded), true
}

// decodeBodySniffing undoes the encoding of a body whose header may be missing
// or wrong. A HAR exported by another tool can carry the compressed bytes with no
// Content-Encoding header at all, or with one that no longer matches the bytes; the
// declared encoding is tried first, then the two forms the bytes themselves prove:
// gzip's magic and a zlib header. Brotli is not self-identifying, so a brotli body
// still needs its header.
func decodeBodySniffing(header http.Header, body []byte, limit int) (out []byte, ok bool) {
	if out, ok := decodeBody(header, body, limit); ok {
		return out, true
	}
	if len(body) < 2 {
		return nil, false
	}
	if body[0] == 0x1f && body[1] == 0x8b {
		return decodeBodyReader(http.Header{"Content-Encoding": {"gzip"}}, bytes.NewReader(body), limit)
	}
	if hasZlibHeader(body) {
		return decodeBodyReader(http.Header{"Content-Encoding": {"deflate"}}, bytes.NewReader(body), limit)
	}
	return nil, false
}

// hasZlibHeader reports whether body starts with an RFC 1950 header: the low
// nibble of the first byte is 8 (deflate), the window size is legal, no preset
// dictionary is declared, and the two-byte header checks out modulo 31. It is the
// same test newDeflateReader uses to tell zlib from a raw deflate stream.
func hasZlibHeader(body []byte) bool {
	if len(body) < 2 {
		return false
	}
	return body[0]&0x0f == 8 && body[0]>>4 <= 7 && body[1]&0x20 == 0 &&
		(uint16(body[0])<<8|uint16(body[1]))%31 == 0
}

// indexBody returns the full-text index text of a compressed body. ok is false
// when the body is not one decodeBody handles, and the index text spill
// computes stands. It does no locking, so callers run it before taking wmu.
func indexBody(header http.Header, body []byte) (text string, ok bool) {
	if len(body) == 0 {
		return "", false
	}
	return indexBodyReader(header, bytes.NewReader(body))
}

func indexBodyReader(header http.Header, body io.Reader) (text string, ok bool) {
	ct := header.Get("Content-Type")
	if isBinaryBody(ct, nil) {
		// A binary content type is never indexed, encoded or not.
		return "", false
	}
	dec, ok := decodeBodyReader(header, body, maxIndexBody)
	if !ok {
		return "", false
	}
	if isBinaryBody(ct, dec) {
		return "", true
	}
	return string(dec), true
}
