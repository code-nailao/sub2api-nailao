package sourcesinvoices

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	invoiceFileLimit = 10 << 20
	invoiceXMLDepth  = 64
	ofdEntryLimit    = 1024
	ofdMemberLimit   = 16 << 20
	ofdExpandedLimit = 32 << 20
	ofdManifestLimit = 1 << 20
)

// validateInvoiceFile checks the uploaded bytes locally. Never include file
// names, parser diagnostics or contents in errors returned to the caller.
func validateInvoiceFile(filename string, data []byte) (format string, err error) {
	if len(data) == 0 || len(data) > invoiceFileLimit {
		return "", errors.New("invalid invoice file size")
	}
	switch invoiceExtension(filename) {
	case ".pdf":
		if validInvoicePDF(data) {
			return "pdf", nil
		}
	case ".ofd":
		if validInvoiceOFD(data) {
			return "ofd", nil
		}
	case ".xml":
		if validInvoiceXML(bytes.NewReader(data), nil) {
			return "xml", nil
		}
	}
	return "", errors.New("invalid invoice file format")
}

func invoiceExtension(filename string) string {
	ext := path.Ext(filename)
	if !validInvoicePath(filename) || strings.Contains(filename, "/") ||
		strings.Trim(strings.TrimSuffix(filename, ext), ". ") == "" {
		return ""
	}
	return strings.ToLower(ext)
}

// Use the same portable path rules on every host, including for ZIP entries.
func validInvoicePath(name string) bool {
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.ContainsAny(name, "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
	}
	return true
}

// Read to EOF, including after the root. Different invoice issuers use
// different namespaces and document names. Only OFD has a fixed root.
func validInvoiceXML(r io.Reader, ofdFiles map[string]bool) bool {
	reader := bufio.NewReader(r)
	if bom, _ := reader.Peek(3); bytes.Equal(bom, []byte("\xef\xbb\xbf")) {
		_, _ = reader.Discard(3)
	}
	decoder := xml.NewDecoder(reader)
	// Some issuers spell the UTF-8 label without the hyphen.
	decoder.CharsetReader = func(label string, r io.Reader) (io.Reader, error) {
		if strings.EqualFold(label, "utf8") {
			return r, nil
		}
		return nil, errors.New("unsupported XML encoding")
	}
	var docRoot *strings.Builder
	depth := 0
	seenRoot := false
	for {
		offset := decoder.InputOffset()
		token, err := decoder.Token()
		if err == io.EOF {
			return seenRoot && depth == 0
		}
		if err != nil {
			return false
		}
		switch v := token.(type) {
		case xml.StartElement:
			if docRoot != nil || depth >= invoiceXMLDepth || len(v.Attr) > 256 {
				return false
			}
			// The XML decoder accepts duplicate attributes even in strict mode.
			if len(v.Attr) > 1 {
				attrs := make(map[xml.Name]bool)
				for _, attr := range v.Attr {
					if attrs[attr.Name] {
						return false
					}
					attrs[attr.Name] = true
				}
			}
			if depth == 0 {
				if seenRoot || (ofdFiles != nil && v.Name.Local != "OFD") {
					return false
				}
				switch strings.ToLower(v.Name.Local) {
				case "html", "svg", "script":
					return false
				}
				seenRoot = true
			} else if ofdFiles != nil && v.Name.Local == "DocRoot" {
				docRoot = new(strings.Builder)
			}
			depth++
		case xml.EndElement:
			if docRoot != nil {
				// A leading slash denotes the root of the OFD package.
				name := strings.TrimPrefix(strings.TrimSpace(docRoot.String()), "/")
				key := strings.ToLower(name)
				if !validInvoicePath(name) || key == "ofd.xml" || !strings.HasSuffix(key, ".xml") || !ofdFiles[key] {
					return false
				}
				docRoot = nil
			}
			depth--
		case xml.CharData:
			if docRoot != nil {
				_, _ = docRoot.Write(v)
			}
			if depth == 0 && len(bytes.Trim(v, " \t\r\n")) != 0 {
				return false
			}
		case xml.Directive: // No DTDs or entity declarations.
			return false
		case xml.ProcInst:
			if offset != 0 || v.Target != "xml" {
				return false
			}
		}
	}
}

func validInvoiceOFD(data []byte) bool {
	if !bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return false
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) > ofdEntryLimit {
		return false
	}
	seen := make(map[string]bool, len(z.File))
	remaining := uint64(ofdExpandedLimit)
	foundManifest := false
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		key := strings.ToLower(name)
		_, duplicate := seen[key]
		if !validInvoicePath(name) || duplicate || f.Flags&1 != 0 || f.Mode().Type()&^fs.ModeDir != 0 {
			return false
		}
		seen[key] = f.Mode().IsRegular()
		if f.Mode().IsDir() {
			if f.UncompressedSize64 != 0 || !strings.HasSuffix(f.Name, "/") {
				return false
			}
			continue
		}
		if f.UncompressedSize64 > ofdMemberLimit || f.UncompressedSize64 > remaining {
			return false
		}
		remaining -= f.UncompressedSize64
		if name == "OFD.xml" {
			if f.UncompressedSize64 > ofdManifestLimit {
				return false
			}
			foundManifest = true
		}
	}
	if !foundManifest {
		return false
	}
	for _, f := range z.File {
		if !f.Mode().IsDir() && !validOFDMember(f, seen) {
			return false
		}
	}
	return true
}

func validOFDMember(f *zip.File, files map[string]bool) bool {
	rc, err := f.Open()
	if err != nil {
		return false
	}
	// The extra byte forces an EOF/checksum check even at the exact limit.
	r := &io.LimitedReader{R: rc, N: int64(f.UncompressedSize64) + 1}
	var ok bool
	if strings.EqualFold(path.Ext(f.Name), ".xml") {
		if f.Name != "OFD.xml" {
			files = nil
		}
		ok = validInvoiceXML(r, files)
	} else {
		_, err = io.Copy(io.Discard, r)
		ok = err == nil
	}
	return rc.Close() == nil && ok && r.N == 1
}

// Validate the final cross-reference section rather than scanning binary
// streams for keywords. Signed PDFs may have several complete revisions.
var (
	pdfHeader      = regexp.MustCompile(`^%PDF-(1\.[0-7]|2\.0)[ \t]*[\r\n]`)
	pdfFooter      = regexp.MustCompile(`^startxref\s+([0-9]{1,10})\s+%%EOF[\s\x00]*$`)
	pdfObject      = regexp.MustCompile(`^(\d{1,10})\s+(\d{1,5})\s+obj\b`)
	pdfSize        = regexp.MustCompile(`/Size\s+(\d{1,10})\b`)
	pdfRoot        = regexp.MustCompile(`/Root\s+(\d{1,10})\s+(\d{1,5})\s+R\b`)
	pdfPrev        = regexp.MustCompile(`/Prev\s+(\d{1,10})\b`)
	pdfCatalog     = regexp.MustCompile(`/Type\s*/Catalog\b`)
	pdfPages       = regexp.MustCompile(`/Pages\s+\d+\s+\d+\s+R\b`)
	pdfSubsection  = regexp.MustCompile(`^(\d{1,10})\s+(\d{1,10})\s+`)
	pdfEntry       = regexp.MustCompile(`^(\d{10})\s+(\d{5})\s+([nf])\s+`)
	pdfXRefType    = regexp.MustCompile(`/Type\s*/XRef\b`)
	pdfWidths      = regexp.MustCompile(`/W\s*\[\s*(\d{1,2})\s+(\d{1,2})\s+(\d{1,2})\s*\]`)
	pdfLength      = regexp.MustCompile(`/Length\s+(\d{1,10})\b`)
	pdfFlate       = regexp.MustCompile(`/Filter\s*(?:/FlateDecode\b|\[\s*/FlateDecode\s*\])`)
	pdfStreamStart = regexp.MustCompile(`>>\s*stream[ \t]*\r?\n`)
	pdfStreamEnd   = regexp.MustCompile(`^\s*endstream\s+endobj\s*$`)
)

func pdfNumber(digits []byte) int {
	n, err := strconv.Atoi(string(digits))
	if err != nil {
		return -1
	}
	return n
}

func validInvoicePDF(data []byte) bool {
	last := bytes.LastIndex(data, []byte("startxref"))
	if last <= 0 || !pdfHeader.Match(data) || !bytes.ContainsAny(data[last-1:last], " \r\n\t") {
		return false
	}
	footer := pdfFooter.FindSubmatch(data[last:])
	if footer == nil {
		return false
	}
	offset := pdfNumber(footer[1])
	if offset <= 0 || offset >= last {
		return false
	}
	section := data[offset:last]
	if bytes.HasPrefix(section, []byte("xref")) {
		return validPDFTable(data, section, offset)
	}
	return validPDFStream(section)
}

func pdfTrailerFields(dict []byte) (size, root, generation int) {
	s, ref := pdfSize.FindSubmatch(dict), pdfRoot.FindSubmatch(dict)
	if s == nil || ref == nil {
		return 0, 0, 0
	}
	size, root, generation = pdfNumber(s[1]), pdfNumber(ref[1]), pdfNumber(ref[2])
	if root <= 0 || root >= size || generation >= 65535 {
		return 0, 0, 0
	}
	return size, root, generation
}

func validPDFTable(data, section []byte, offset int) bool {
	entries, trailer, ok := bytes.Cut(section[4:], []byte("trailer"))
	if !ok || len(entries) == 0 || !bytes.ContainsAny(entries[:1], " \t\r\n") {
		return false
	}
	// A linearized PDF's first table can point forward to its main table.
	trailer, _, linearized := bytes.Cut(trailer, []byte("startxref"))
	trailer = bytes.TrimSpace(trailer)
	if !bytes.HasPrefix(trailer, []byte("<<")) || !bytes.HasSuffix(trailer, []byte(">>")) {
		return false
	}
	size, root, generation := pdfTrailerFields(trailer)
	if size == 0 {
		return false
	}
	prev := pdfPrev.FindSubmatch(trailer)
	if prev != nil {
		pos := pdfNumber(prev[1])
		if pos <= 0 || pos >= len(data) || pos == offset || linearized != (pos > offset) {
			return false
		}
		if !bytes.HasPrefix(data[pos:], []byte("xref")) && !pdfObject.Match(data[pos:]) {
			return false
		}
	} else if linearized {
		return false
	}
	var positions []int
	foundRoot := false
	entries = bytes.TrimLeft(entries, " \t\r\n")
	for len(entries) > 0 {
		sub := pdfSubsection.FindSubmatch(entries)
		if sub == nil {
			return false
		}
		first, count := pdfNumber(sub[1]), pdfNumber(sub[2])
		if first < 0 || count <= 0 || first > size-count {
			return false
		}
		entries = entries[len(sub[0]):]
		for i := range count {
			row := pdfEntry.FindSubmatch(entries)
			if row == nil {
				return false
			}
			entries = entries[len(row[0]):]
			if row[3][0] == 'f' {
				continue
			}
			pos := pdfNumber(row[1])
			if pos <= 0 || pos >= len(data) || (!linearized && pos >= offset) {
				return false
			}
			obj := pdfObject.FindSubmatch(data[pos:min(pos+64, len(data))])
			if obj == nil || pdfNumber(obj[1]) != first+i || pdfNumber(obj[2]) != pdfNumber(row[2]) {
				return false
			}
			positions = append(positions, pos)
			if first+i == root {
				body, _, end := bytes.Cut(data[pos+len(obj[0]):], []byte("endobj"))
				body = bytes.TrimSpace(body)
				if foundRoot || !end || pdfNumber(obj[2]) != generation || !pdfCatalog.Match(body) || !pdfPages.Match(body) ||
					!bytes.HasPrefix(body, []byte("<<")) || !bytes.HasSuffix(body, []byte(">>")) {
					return false
				}
				foundRoot = true
			}
		}
	}
	// A signature update can reuse the catalog from an earlier revision.
	if len(positions) == 0 || (!foundRoot && prev == nil) {
		return false
	}
	// Object numbers need not follow file order. Bound each search by the
	// next indexed offset so that a later object cannot supply a missing end.
	slices.Sort(positions)
	end := offset
	if linearized {
		end = len(data)
	}
	for i := len(positions) - 1; i >= 0; i-- {
		if !bytes.Contains(data[positions[i]:end], []byte("endobj")) {
			return false
		}
		end = positions[i]
	}
	return true
}

// PDF 1.5+ may store the catalog in a compressed object stream. Check the
// cross-reference stream and its extent without rendering any page data.
func validPDFStream(section []byte) bool {
	obj := pdfObject.FindSubmatch(section)
	if obj == nil {
		return false
	}
	section = bytes.TrimSpace(section[len(obj[0]):])
	start := pdfStreamStart.FindIndex(section)
	if start == nil || !bytes.HasPrefix(section, []byte("<<")) {
		return false
	}
	dict := section[:start[0]]
	size, root, _ := pdfTrailerFields(dict)
	id := pdfNumber(obj[1])
	length, widths := pdfLength.FindSubmatch(dict), pdfWidths.FindSubmatch(dict)
	if id <= 0 || id >= size || id == root || length == nil || widths == nil || !pdfXRefType.Match(dict) {
		return false
	}
	body := section[start[1]:]
	n := pdfNumber(length[1])
	width := pdfNumber(widths[1]) + pdfNumber(widths[2]) + pdfNumber(widths[3])
	if width == 0 || n <= 0 || n > len(body) || !pdfStreamEnd.Match(body[n:]) {
		return false
	}
	if bytes.Contains(dict, []byte("/Filter")) {
		if !pdfFlate.Match(dict) {
			return false
		}
		rc, err := zlib.NewReader(bytes.NewReader(body[:n]))
		if err != nil {
			return false
		}
		const expandedLimit = 16 << 20
		count, err := io.Copy(io.Discard, io.LimitReader(rc, expandedLimit+1))
		if rc.Close() != nil || err != nil || count == 0 || count > expandedLimit {
			return false
		}
		n = int(count)
	}
	// Partial indexes and predictors can change the encoded row count or width.
	return bytes.Contains(dict, []byte("/Index")) || bytes.Contains(dict, []byte("/DecodeParms")) ||
		(n%width == 0 && n/width == size)
}
