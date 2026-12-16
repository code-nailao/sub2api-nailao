package sourcestickets

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"golang.org/x/image/riff"
	"golang.org/x/image/webp"
)

const (
	maxImageBytes      = 5 << 20
	maxImageFiles      = 4
	maxPayloadBytes    = 64 << 10
	maxSubmissionBytes = maxImageFiles*maxImageBytes + maxPayloadBytes + (64 << 10) // multipart framing
	maxImageSide       = 16384
	maxImagePixels     = 16 << 20
	maxAnimationFrames = 256
	maxAnimationPixels = 64 << 20
)

var (
	errImageInvalid = errors.New("请上传有效的 PNG、JPEG、WebP 或 GIF 图片")
	errImageLimit   = errors.New("图片数量、大小、分辨率或动画帧数超限，最多上传 4 张，每张不超过 5 MiB")
)

type imageFile struct {
	Data        []byte
	ContentType string
}

func decodeSubmission(c *gin.Context, dst any) ([]imageFile, error) {
	req := c.Request
	mediaType, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if mediaType != "multipart/form-data" {
		return nil, decodePayload(req.Body, dst)
	}
	if err != nil || params["boundary"] == "" {
		return nil, errInvalid
	}
	if req.ContentLength > maxSubmissionBytes {
		return nil, errImageLimit
	}

	body := &io.LimitedReader{R: req.Body, N: maxSubmissionBytes + 1}
	files, err := readSubmissionParts(multipart.NewReader(body, params["boundary"]), dst)
	if err == nil {
		// Count even the epilogue of a request without Content-Length.
		if _, readErr := io.Copy(io.Discard, body); readErr != nil {
			return nil, errInvalid
		}
	}
	if body.N == 0 {
		return nil, errImageLimit
	}
	if err != nil {
		return nil, err
	}
	for i := range files {
		files[i].ContentType, err = validateImage(files[i].Data)
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

// Stream parts directly so uploaded originals never spill to temporary files.
func readSubmissionParts(parts *multipart.Reader, dst any) ([]imageFile, error) {
	var files []imageFile
	var seenPayload bool
	for {
		part, err := parts.NextRawPart()
		if err == io.EOF {
			break
		}
		if errors.Is(err, multipart.ErrMessageTooLarge) {
			return nil, errImageLimit
		}
		if err != nil || part.Header.Get("Content-Transfer-Encoding") != "" {
			return nil, errInvalid
		}
		switch part.FormName() {
		case "payload":
			if seenPayload || part.FileName() != "" {
				return nil, errInvalid
			}
			if err := decodePayload(part, dst); err != nil {
				return nil, err
			}
			seenPayload = true
		case "files":
			if len(files) >= maxImageFiles {
				return nil, errImageLimit
			}
			if part.FileName() == "" {
				return nil, errInvalid
			}
			data, err := io.ReadAll(io.LimitReader(part, maxImageBytes+1))
			if len(data) > maxImageBytes {
				return nil, errImageLimit
			}
			if err != nil {
				return nil, errInvalid
			}
			files = append(files, imageFile{Data: data})
		default:
			return nil, errInvalid
		}
	}
	if !seenPayload || len(files) == 0 {
		return nil, errInvalid
	}
	return files, nil
}

func decodePayload(r io.Reader, dst any) error {
	data, err := io.ReadAll(io.LimitReader(r, maxPayloadBytes+1))
	if err != nil || len(data) > maxPayloadBytes || !utf8.Valid(data) {
		return errInvalid
	}
	data = bytes.TrimLeft(data, " \t\r\n")
	if len(data) == 0 || data[0] != '{' {
		return errInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		return errInvalid
	}
	return nil
}

func validateImage(data []byte) (string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return "", errImageInvalid
	}
	if cfg.Width > maxImageSide || cfg.Height > maxImageSide || cfg.Width*cfg.Height > maxImagePixels {
		return "", errImageLimit
	}

	// Decode pixels only after bounding allocations. Ignore the filename and claimed MIME type.
	r := bytes.NewReader(data)
	switch format {
	case "png":
		_, err = png.Decode(r)
		if r.Len() != 0 {
			return "", errImageInvalid
		}
	case "jpeg":
		_, err = jpeg.Decode(r)
		if !bytes.HasSuffix(data, []byte{0xff, 0xd9}) {
			return "", errImageInvalid
		}
	case "webp":
		if binary.LittleEndian.Uint32(data[4:8]) != uint32(len(data)-8) {
			return "", errImageInvalid
		}
		if len(data) >= 30 && string(data[12:16]) == "VP8X" && data[20]&0x02 != 0 {
			if err := validateAnimatedWebP(data, cfg); err != nil {
				return "", err
			}
		} else {
			_, err = webp.Decode(r)
		}
	case "gif":
		if err := validateGIF(data); err != nil {
			return "", err
		}
	default:
		return "", errImageInvalid
	}
	if err != nil {
		return "", errImageInvalid
	}
	return "image/" + format, nil
}

// gif.Decode stops after one frame. Replay the global header for each frame
// to validate the whole animation without retaining every frame as DecodeAll does.
func validateGIF(data []byte) error {
	tail := bytes.NewReader(data)
	if _, err := gif.DecodeConfig(tail); err != nil {
		return errImageInvalid
	}
	header := data[:len(data)-tail.Len()]
	r := bufio.NewReader(nil)
	pixels := 0
	for frame := 0; frame < maxAnimationFrames; frame++ {
		r.Reset(io.MultiReader(bytes.NewReader(header), tail))
		img, err := gif.Decode(r)
		if err != nil || img.Bounds().Empty() {
			return errImageInvalid
		}
		pixels += img.Bounds().Dx() * img.Bounds().Dy()
		if pixels > maxAnimationPixels {
			return errImageLimit
		}
		// Return bytes read ahead by bufio to the next frame.
		if _, err := tail.Seek(-int64(r.Buffered()), io.SeekCurrent); err != nil {
			return errImageInvalid
		}
		if tail.Len() <= 1 {
			if tail.Len() != 1 || data[len(data)-1] != 0x3b {
				return errImageInvalid
			}
			return nil
		}
	}
	return errImageLimit
}

// x/image/webp decodes still images. Each ANMF contains a frame rectangle
// followed by the same encoded chunks as a still WebP, possibly with alpha.
func validateAnimatedWebP(data []byte, canvas image.Config) error {
	_, chunks, err := riff.NewReader(bytes.NewReader(data))
	if err != nil {
		return errImageInvalid
	}
	u24 := func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }
	seenAnim := false
	frames, pixels := 0, 0
	for {
		id, size, chunk, err := chunks.Next()
		if err == io.EOF && frames > 0 {
			return nil
		}
		if err != nil {
			return errImageInvalid
		}
		switch string(id[:]) {
		case "ANIM":
			if seenAnim || size != 6 {
				return errImageInvalid
			}
			seenAnim = true
		case "ANMF":
			var frame [20]byte // 16-byte frame header plus the first chunk ID
			if _, err := io.ReadFull(chunk, frame[:]); err != nil || !seenAnim {
				return errImageInvalid
			}
			x, y := u24(frame[:])*2, u24(frame[3:])*2
			w, h := u24(frame[6:])+1, u24(frame[9:])+1
			if x+w > canvas.Width || y+h > canvas.Height {
				return errImageInvalid
			}
			frames++
			pixels += w * h
			if frames > maxAnimationFrames || pixels > maxAnimationPixels {
				return errImageLimit
			}

			// Reuse VP8X with the bounded frame dimensions. The decoder checks
			// these against the compressed bitstream before allocating pixels.
			header := bytes.Clone(data[:30])
			binary.LittleEndian.PutUint32(header[4:], uint32(len(header)-8)+size-16)
			header[20] = 0
			if string(frame[16:]) == "ALPH" {
				header[20] = 0x10
			}
			copy(header[24:], frame[6:12])
			if _, err := webp.Decode(io.MultiReader(bytes.NewReader(header), bytes.NewReader(frame[16:]), chunk)); err != nil {
				return errImageInvalid
			}
		case "VP8 ", "VP8L", "ALPH":
			return errImageInvalid
		}
	}
}
