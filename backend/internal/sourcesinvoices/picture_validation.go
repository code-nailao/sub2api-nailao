package sourcesinvoices

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"

	"golang.org/x/sync/semaphore"
)

const (
	invoicePictureCount = 3
	invoicePictureLimit = 25 << 20
	invoicePictureSide  = 16384
	// Full-page scans and high-resolution phone photos can exceed 16 MP.
	invoicePicturePixels = 50_000_000
)

var (
	// A small JPEG can still require a large pixel buffer. Limit simultaneous
	// decodes by pixel count across requests without blocking unrelated routes.
	pictureDecodes = semaphore.NewWeighted(invoicePicturePixels)

	errPicture              = errors.New("请上传扩展名与内容一致的 JPG 或 PNG 图片")
	errPictureLimit         = fmt.Errorf("补充图片最多 %d 张，每张不超过 %d MiB", invoicePictureCount, invoicePictureLimit>>20)
	errPictureResolution    = fmt.Errorf("补充图片不得超过 %d 万像素，单边不超过 %d 像素", invoicePicturePixels/10000, invoicePictureSide)
	errPictureNeedsOriginal = errors.New("图片仅作补充，请先上传或同时提交 PDF、OFD 或 XML 原件")
)

// Match the extension to a specific decoder, cap allocation before decoding
// pixels, and keep the original bytes. A MIME header is not proof of format.
func validateInvoicePicture(ctx context.Context, name string, data []byte) (string, error) {
	if len(data) > invoicePictureLimit {
		return "", errPictureLimit
	}
	var cfg image.Config
	var err error
	var format string
	switch invoiceExtension(name) {
	case ".jpg", ".jpeg":
		format = "jpg"
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(data))
	case ".png":
		format = "png"
		cfg, err = png.DecodeConfig(bytes.NewReader(data))
	default:
		return "", errPicture
	}
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return "", errPicture
	}
	if cfg.Width > invoicePictureSide || cfg.Height > invoicePictureSide || cfg.Width*cfg.Height > invoicePicturePixels {
		return "", errPictureResolution
	}
	pixels := int64(cfg.Width) * int64(cfg.Height)
	if err := pictureDecodes.Acquire(ctx, pixels); err != nil {
		return "", err
	}
	defer pictureDecodes.Release(pixels)
	if format == "png" {
		if !staticPNG(data) {
			return "", errPicture
		}
		r := bytes.NewReader(data)
		if _, err := png.Decode(r); err != nil || r.Len() != 0 {
			return "", errPicture
		}
	} else {
		if !bytes.HasSuffix(data, []byte{0xff, 0xd9}) {
			return "", errPicture
		}
		// Separate the final EOI so decoder read-ahead cannot disguise
		// trailing bytes (including another complete JPEG).
		end := bytes.NewReader(data[len(data)-2:])
		r := io.MultiReader(bytes.NewReader(data[:len(data)-2]), end)
		if _, err := jpeg.Decode(r); err != nil || end.Len() != 0 {
			return "", errPicture
		}
	}
	return format, nil
}

// png.Decode ignores APNG frames. Do not accept pixels we did not validate.
func staticPNG(data []byte) bool {
	for offset := 8; offset+12 <= len(data); {
		chunk := data[offset:]
		n := binary.BigEndian.Uint32(chunk)
		if n > uint32(len(chunk)-12) {
			return false
		}
		switch string(chunk[4:8]) {
		case "acTL", "fcTL", "fdAT":
			return false
		case "IEND":
			return true
		}
		offset += 12 + int(n)
	}
	return false
}
