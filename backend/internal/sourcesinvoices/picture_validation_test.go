package sourcesinvoices

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/stretchr/testify/require"
)

func invoiceTestPicture(t *testing.T, format string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(1, 1, color.RGBA{R: 180, A: 255})
	var b bytes.Buffer
	switch format {
	case "jpg":
		require.NoError(t, jpeg.Encode(&b, img, nil))
	case "png":
		require.NoError(t, png.Encode(&b, img))
	default:
		t.Fatal("unexpected picture fixture")
	}
	return b.Bytes()
}

func withPNGChunk(img []byte, kind string, payloadSize int) []byte {
	chunk := make([]byte, payloadSize+12)
	binary.BigEndian.PutUint32(chunk, uint32(payloadSize))
	copy(chunk[4:], kind)
	binary.BigEndian.PutUint32(chunk[len(chunk)-4:], crc32.ChecksumIEEE(chunk[4:len(chunk)-4]))
	return bytes.Join([][]byte{img[:33], chunk, img[33:]}, nil)
}

func TestInvoicePictureValidation(t *testing.T) {
	jpg, pic := invoiceTestPicture(t, "jpg"), invoiceTestPicture(t, "png")
	for name, data := range map[string][]byte{"a.jpg": jpg, "示例.JPeG": jpg, "2.PNG": pic} {
		got, err := validateInvoicePicture(t.Context(), name, data)
		require.NoError(t, err)
		if name == "2.PNG" {
			require.Equal(t, "png", got)
		} else {
			require.Equal(t, "jpg", got)
		}
		_, err = validateInvoiceFile(name, data)
		require.Error(t, err, "pictures must not pass as originals")
	}
	for _, name := range []string{"", ".png", "pic", "a.jpg", "a.png.exe", "a.png ", "a.gif", "a.webp", "a.xml",
		"../a.png", "folder/a.png", "a\\b.png", "a\u202e.png", "a\x00.png"} {
		_, err := validateInvoicePicture(t.Context(), name, pic)
		require.ErrorIs(t, err, errPicture, name)
	}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"a.jpg", nil}, {"a.png", jpg}, {"a.jpg", []byte("<Invoice/>")},
		{"a.jpg", jpg[:len(jpg)-3]}, {"a.png", pic[:len(pic)-3]},
		{"a.jpg", bytes.Repeat(jpg, 2)}, {"a.png", bytes.Repeat(pic, 2)},
		{"a.jpg", append(bytes.Clone(jpg), 0)}, {"a.png", append(bytes.Clone(pic), 0)},
		{"a.png", withPNGChunk(pic, "acTL", 8)},
	} {
		_, err := validateInvoicePicture(t.Context(), tc.name, tc.data)
		require.ErrorIs(t, err, errPicture)
	}
}

func TestInvoicePictureRequiresDecodablePixels(t *testing.T) {
	// Preserve both the header and the end marker. Extension, dimensions
	// and magic bytes alone would all accept these broken images.
	pic := invoiceTestPicture(t, "png")
	idat := bytes.Index(pic, []byte("IDAT"))
	require.Positive(t, idat)
	pic[idat+4] ^= 0xff
	jpg := invoiceTestPicture(t, "jpg")
	sos := bytes.Index(jpg, []byte{0xff, 0xda})
	require.Positive(t, sos)
	start := sos + 2 + int(binary.BigEndian.Uint16(jpg[sos+2:]))
	jpg = append(jpg[:start], 0xff, 0xd9)
	for name, data := range map[string][]byte{"a.png": pic, "b.jpg": jpg} {
		_, _, err := image.DecodeConfig(bytes.NewReader(data))
		require.NoError(t, err)
		_, err = validateInvoicePicture(t.Context(), name, data)
		require.ErrorIs(t, err, errPicture)
	}
}

func TestInvoicePictureBounds(t *testing.T) {
	pic := invoiceTestPicture(t, "png")
	full := withPNGChunk(pic, "paDd", invoicePictureLimit-len(pic)-12)
	require.Len(t, full, 25<<20)
	_, err := validateInvoicePicture(t.Context(), "a.png", full)
	require.NoError(t, err)
	_, err = validateInvoicePicture(t.Context(), "a.png", append(full, 0))
	require.ErrorIs(t, err, errPictureLimit)

	// Change only the dimensions; checking the header must reject these
	// before a decoder allocates the corresponding pixel buffer.
	for _, size := range [][2]int{{invoicePictureSide + 1, 1}, {1, invoicePictureSide + 1}, {10000, 5001}} {
		large := bytes.Clone(pic)
		binary.BigEndian.PutUint32(large[16:], uint32(size[0]))
		binary.BigEndian.PutUint32(large[20:], uint32(size[1]))
		binary.BigEndian.PutUint32(large[29:], crc32.ChecksumIEEE(large[12:29]))
		_, err = validateInvoicePicture(t.Context(), "a.png", large)
		require.ErrorIs(t, err, errPictureResolution)
		jpg := invoiceTestPicture(t, "jpg")
		sof := bytes.Index(jpg, []byte{0xff, 0xc0})
		require.GreaterOrEqual(t, sof, 0)
		binary.BigEndian.PutUint16(jpg[sof+5:], uint16(size[1]))
		binary.BigEndian.PutUint16(jpg[sof+7:], uint16(size[0]))
		_, err = validateInvoicePicture(t.Context(), "a.jpeg", jpg)
		require.ErrorIs(t, err, errPictureResolution)
	}
}

func TestInvoicePictureScanAndCanceledDecode(t *testing.T) {
	// A monochrome scan can exceed the former pixel limit while remaining
	// much smaller than the byte cap. Validate an actual, decodable image.
	var b bytes.Buffer
	scan := image.NewGray(image.Rect(0, 0, 4200, 4100))
	require.NoError(t, png.Encode(&b, scan))
	format, err := validateInvoicePicture(t.Context(), "scan.png", b.Bytes())
	require.NoError(t, err)
	require.Equal(t, "png", format)
	require.True(t, pictureDecodes.TryAcquire(invoicePicturePixels))
	defer pictureDecodes.Release(invoicePicturePixels)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = validateInvoicePicture(canceled, "scan.png", b.Bytes())
	require.ErrorIs(t, err, context.Canceled)
}
