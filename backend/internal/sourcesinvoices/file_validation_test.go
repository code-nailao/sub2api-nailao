package sourcesinvoices

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io/fs"
	"strings"
	"testing"
)

func checkInvoiceFile(t *testing.T, name string, data []byte, want string) {
	t.Helper()
	got, err := validateInvoiceFile(name, data)
	if got != want || (err == nil) != (want != "") {
		t.Fatalf("got format %q, error %v, want format %q", got, err, want)
	}
}

func TestValidateInvoiceFileNameAndSize(t *testing.T) {
	doc := []byte("<Invoice/>")
	for _, name := range []string{"", "invoice", ".xml", " .xml", "invoice.zip", "invoice.xml.exe", "invoice.xml ",
		"../invoice.xml", "dir/invoice.xml", "dir\\invoice.xml", "x:invoice.xml", "x\x00.xml", "x\r\n.xml", "x\u202e.xml"} {
		checkInvoiceFile(t, name, doc, "")
	}
	checkInvoiceFile(t, "电子发票.副本.XmL", doc, "xml")
	checkInvoiceFile(t, "invoice.pdf", doc, "")
	checkInvoiceFile(t, "invoice.ofd", doc, "")
	checkInvoiceFile(t, "invoice.xml", nil, "")
	limit := bytes.Repeat([]byte(" "), (10<<20)+1)
	copy(limit, doc)
	checkInvoiceFile(t, "invoice.xml", limit[:len(limit)-1], "xml")
	checkInvoiceFile(t, "invoice.xml", limit, "")
}

func TestValidateInvoiceXML(t *testing.T) {
	for _, doc := range []string{
		"\xef\xbb\xbf" + `<?xml version="1.0" encoding="UTF-8"?><e:Invoice xmlns:e="urn:invoice"><e:备注>电子 &amp; 纸质</e:备注></e:Invoice>`,
		`<?xml version="1.0" encoding="UTF8"?><EInvoice/>`,
		`<!--metadata--><电子发票><![CDATA[<text>]]></电子发票>`,
		strings.Repeat("<a>", invoiceXMLDepth) + strings.Repeat("</a>", invoiceXMLDepth),
	} {
		checkInvoiceFile(t, "invoice.xml", []byte(doc), "xml")
	}
	for _, doc := range []string{
		" ", "<!--no document-->", "<a>", "</a>", "<a></b>", "<a/><b/>", "x<a/>", "<a/>x",
		"<a>&unknown;</a>", "<!DOCTYPE a><a/>", `<!DOCTYPE a [<!ENTITY x SYSTEM "urn:external">]><a>&x;</a>`,
		`<?xml version="1.0" encoding="unsafe"?><a/>`, `<a x="one" x="two"/>`,
		`<?xml-stylesheet href="urn:external"?><a/>`, `<a><?xml version="1.0"?></a>`, "<svg/>", "<html/>",
		strings.Repeat("<a>", invoiceXMLDepth+1) + strings.Repeat("</a>", invoiceXMLDepth+1),
	} {
		checkInvoiceFile(t, "invoice.xml", []byte(doc), "")
	}
}

// Build real byte offsets for a one-page document. All fixture bytes are local.
func invoiceTestPDF(stream, incremental bool) []byte {
	var buf bytes.Buffer
	_, _ = buf.WriteString("%PDF-1.7\r\n%\xff\xff\xff\xff\r\n")
	var offsets []int
	for i, body := range []string{
		"<</Type/Catalog/Pages 2 0 R>>",
		"<< /Type /Pages /Count 1 /Kids [3 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] >>",
	} {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\r\n%s\r\nendobj\r\n", i+1, body)
	}
	xref := buf.Len()
	if stream {
		_, _ = buf.WriteString("4 0 obj\n<< /Type/XRef /Root 1 0 R /Size 5 /W [1 4 2] /Length 35 >>\nstream\n")
		_, _ = buf.Write([]byte{0, 0, 0, 0, 0, 255, 255})
		for _, offset := range append(offsets, xref) {
			_ = buf.WriteByte(1)
			_, _ = buf.Write(binary.BigEndian.AppendUint32(nil, uint32(offset)))
			_, _ = buf.Write([]byte{0, 0})
		}
		_, _ = buf.WriteString("\nendstream\nendobj\n")
	} else {
		_, _ = buf.WriteString("xref\r\n0 4\r\n0000000000 65535 f\r\n")
		for _, offset := range offsets {
			fmt.Fprintf(&buf, "%010d 00000 n\r\n", offset)
		}
		_, _ = buf.WriteString("trailer\r\n<< /Root 1 0 R /Size 4 >>\r\n")
	}
	fmt.Fprintf(&buf, "startxref\r\n%d\r\n%%%%EOF\r\n", xref)
	if incremental {
		updated := buf.Len()
		_, _ = buf.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 300] >>\nendobj\n")
		last := buf.Len()
		fmt.Fprintf(&buf, "xref\n3 1\n%010d 00000 n \ntrailer\n<</Size 4/Prev %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", updated, xref, last)
	}
	return buf.Bytes()
}

func TestValidateInvoicePDFCompressedIndex(t *testing.T) {
	base := invoiceTestPDF(true, false)
	header, rest, ok := bytes.Cut(base, []byte("/Length 35 >>\nstream\n"))
	if !ok {
		t.Fatal("missing stream fixture")
	}
	var compressed bytes.Buffer
	w := zlib.NewWriter(&compressed)
	if _, err := w.Write(rest[:35]); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	var pdf bytes.Buffer
	_, _ = pdf.Write(header)
	fmt.Fprintf(&pdf, "/Filter/FlateDecode/Length %d >>\nstream\n", compressed.Len())
	_, _ = pdf.Write(compressed.Bytes())
	last := pdf.Len() - 1
	_, _ = pdf.Write(rest[35:])
	checkInvoiceFile(t, "invoice.pdf", pdf.Bytes(), "pdf")
	pdf.Bytes()[last] ^= 1
	checkInvoiceFile(t, "invoice.pdf", pdf.Bytes(), "")
}

func TestValidateInvoicePDF(t *testing.T) {
	classic, stream := invoiceTestPDF(false, false), invoiceTestPDF(true, false)
	checkInvoiceFile(t, "invoice.PDF", classic, "pdf")
	checkInvoiceFile(t, "invoice.pdf", stream, "pdf")
	checkInvoiceFile(t, "invoice.pdf", invoiceTestPDF(false, true), "pdf")
	checkInvoiceFile(t, "invoice.pdf", invoiceTestPDF(true, true), "pdf")
	checkInvoiceFile(t, "invoice.xml", classic, "")
	for _, doc := range [][]byte{
		[]byte("%PDF-1.4\n%%EOF\n"), []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\nstartxref\n9\n%%EOF"),
		classic[:len(classic)-7], append(bytes.Clone(classic), 'x'),
		bytes.Replace(classic, []byte("1.7"), []byte("9.9"), 1),
		bytes.Replace(classic, []byte("endobj"), []byte("broken"), 1),
		bytes.Replace(classic, []byte("/Catalog"), []byte("/Unknown"), 1),
		bytes.Replace(classic, []byte("1 0 obj"), []byte("9 0 obj"), 1),
		bytes.Replace(classic, []byte("/Root 1"), []byte("/Root 8"), 1),
		bytes.Replace(classic, []byte("0 4\r"), []byte("0 8\r"), 1),
		bytes.Replace(classic, []byte("startxref\r\n"), []byte("startxref\r\n9999999999"), 1),
		bytes.Replace(invoiceTestPDF(false, true), []byte("/Prev "), []byte("/Prev 0 "), 1),
		bytes.Replace(stream, []byte("[1 4 2]"), []byte("[1 4 1]"), 1),
		bytes.Replace(stream, []byte("/XRef"), []byte("/Page"), 1),
		bytes.Replace(stream, []byte("/Length 35"), []byte("/Length 37"), 1),
		bytes.Replace(stream, []byte("endstream"), []byte("endbroken"), 1),
	} {
		checkInvoiceFile(t, "invoice.pdf", doc, "")
	}
}

type ofdTestEntry struct {
	name string
	body string
	mode fs.FileMode
}

func invoiceTestOFD(t *testing.T, entries ...ofdTestEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		w, err := writer.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestValidateInvoiceOFD(t *testing.T) {
	manifest := ofdTestEntry{name: "OFD.xml", body: `<ofd:OFD xmlns:ofd="urn:ofd"><ofd:DocBody><ofd:DocRoot>Doc_0/Document.xml</ofd:DocRoot></ofd:DocBody></ofd:OFD>`}
	document := ofdTestEntry{name: "Doc_0/Document.xml", body: "<Document/>"}
	archive := invoiceTestOFD(t, manifest, ofdTestEntry{name: "Doc_0/"}, document, ofdTestEntry{name: "Doc_0/附件.bin", body: "\x00\xff"})
	checkInvoiceFile(t, "invoice.OFD", archive, "ofd")
	for _, file := range []string{"/Doc_0/Document.xml", "Doc_0/<![CDATA[Document.xml]]>"} {
		root := strings.Replace(manifest.body, document.name, file, 1)
		checkInvoiceFile(t, "invoice.ofd", invoiceTestOFD(t, ofdTestEntry{name: manifest.name, body: root}, document), "ofd")
	}
	for _, file := range []string{"../Document.xml", "OFD.xml", "missing.xml", "<nested/>", ""} {
		root := strings.Replace(manifest.body, document.name, file, 1)
		checkInvoiceFile(t, "invoice.ofd", invoiceTestOFD(t, ofdTestEntry{name: manifest.name, body: root}, document), "")
	}
	checkInvoiceFile(t, "invoice.pdf", archive, "")
	checkInvoiceFile(t, "invoice.ofd", archive[:len(archive)-1], "")
	checkInvoiceFile(t, "invoice.ofd", invoiceTestOFD(t, document), "")
	for _, body := range []string{"<Other/>", "<OFD>", "<!DOCTYPE OFD><OFD/>", "<OFD/><OFD/>"} {
		checkInvoiceFile(t, "invoice.ofd", invoiceTestOFD(t, ofdTestEntry{name: "OFD.xml", body: body}, document), "")
	}
	for _, extra := range []ofdTestEntry{
		manifest, {name: "ofd.xml", body: "<OFD/>"}, {name: "folder/../escape"}, {name: "/absolute"}, {name: "a\\b"},
		{name: "./a"}, {name: "C:/a"}, {name: "a//b"}, {name: "a\x00b"}, {name: "link", mode: fs.ModeSymlink},
		{name: "Doc_0/Extra.XML", body: "<!DOCTYPE a><a/>"},
	} {
		checkInvoiceFile(t, "invoice.ofd", invoiceTestOFD(t, manifest, document, extra), "")
	}
	// Damage a binary member's CRC. Reading only OFD.xml would miss it.
	index := bytes.LastIndex(archive, []byte("PK\x01\x02"))
	archive[index+16] ^= 1
	checkInvoiceFile(t, "invoice.ofd", archive, "")
}

func TestValidateInvoiceOFDLimits(t *testing.T) {
	manifest := ofdTestEntry{name: "OFD.xml", body: "<OFD/>"}
	entries := []ofdTestEntry{manifest}
	for i := range ofdEntryLimit {
		entries = append(entries, ofdTestEntry{name: fmt.Sprintf("part%d", i)})
	}
	checkInvoiceFile(t, "invoice.ofd", invoiceTestOFD(t, entries...), "")
	oversized := strings.Repeat(" ", ofdMemberLimit+1)
	checkInvoiceFile(t, "invoice.ofd", invoiceTestOFD(t, ofdTestEntry{name: "OFD.xml", body: "<OFD/>" + oversized[:ofdManifestLimit]}), "")
	checkInvoiceFile(t, "invoice.ofd", invoiceTestOFD(t, manifest, ofdTestEntry{name: "large", body: oversized}), "")
	checkInvoiceFile(t, "invoice.ofd", invoiceTestOFD(t, manifest, ofdTestEntry{name: "a", body: oversized[1:]}, ofdTestEntry{name: "b", body: oversized[1:]}), "")
}
