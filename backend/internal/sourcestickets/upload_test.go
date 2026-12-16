package sourcestickets

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type uploadTestInput struct {
	Body     string `json:"body"`
	ClientID string `json:"client_id"`
}

type uploadPart struct {
	field, filename string
	data            []byte
}

func uploadForm(t *testing.T, parts ...uploadPart) *gin.Context {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for _, part := range parts {
		if part.filename == "" {
			require.NoError(t, w.WriteField(part.field, string(part.data)))
			continue
		}
		file, err := w.CreateFormFile(part.field, part.filename)
		require.NoError(t, err)
		_, err = file.Write(part.data)
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	req := httptest.NewRequest(http.MethodPost, "/tickets", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	return &gin.Context{Request: req}
}

func uploadImages(t *testing.T) []imageFile {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, 2, 1), color.Palette{color.Black, color.White})
	img.SetColorIndex(0, 0, 1)
	var p, j, g bytes.Buffer
	require.NoError(t, png.Encode(&p, img))
	require.NoError(t, jpeg.Encode(&j, img, nil))
	require.NoError(t, gif.EncodeAll(&g, &gif.GIF{
		Image: []*image.Paletted{img, img}, Delay: []int{2, 3},
	}))
	// Synthetic 2x1 lossless WebP.
	w, err := base64.StdEncoding.DecodeString("UklGRiAAAABXRUJQVlA4TBQAAAAvAQAAAA/wl6RCHuFm/qNCRvQ/AA==")
	require.NoError(t, err)
	return []imageFile{{p.Bytes(), "image/png"}, {j.Bytes(), "image/jpeg"}, {g.Bytes(), "image/gif"}, {w, "image/webp"}}
}

func TestDecodeSubmissionPayload(t *testing.T) {
	longText := strings.Repeat("📷", 10000)
	file := uploadPart{"files", "screen.png", uploadImages(t)[0].Data}
	for _, tc := range []struct {
		name, raw, want string
	}{
		{"long", `{"body":"` + longText + `"}`, longText},
		{"short", " \n" + `{"body":"ok"}` + "\n", "ok"},
		{"unknown", `{"body":"ok","is_staff":true}`, ""},
		{"extra value", `{"body":"ok"}{}`, ""},
		{"trailing junk", `{"body":"ok"}!`, ""},
		{"null", `null`, ""},
		{"empty", "", ""},
		{"bad UTF-8", `{"body":"` + "\xff" + `"}`, ""},
		{"oversize", strings.Repeat(" ", 1<<16) + `{"body":"ok"}`, ""},
		{"oversize suffix", `{"body":"ok"}` + strings.Repeat(" ", 1<<16), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/tickets", strings.NewReader(tc.raw))
			req.Header.Set("Content-Type", "application/json; charset=utf-8")
			for i, c := range []*gin.Context{{Request: req}, uploadForm(t, file, uploadPart{"payload", "", []byte(tc.raw)})} {
				var in uploadTestInput
				files, err := decodeSubmission(c, &in)
				if tc.want == "" {
					require.ErrorIs(t, err, errInvalid)
					require.Nil(t, files)
					continue
				}
				require.NoError(t, err)
				require.Equal(t, tc.want, in.Body)
				require.Len(t, files, i)
			}
		})
	}
}

func TestDecodeSubmissionImages(t *testing.T) {
	want := uploadImages(t)
	parts := []uploadPart{{"payload", "", []byte(`{"body":"ok","client_id":"00000000-0000-4000-8000-000000000001"}`)}}
	for _, f := range want {
		// All parts declare application/octet-stream and the same unrelated filename.
		parts = append(parts, uploadPart{"files", "sample.txt", f.Data})
	}
	c := uploadForm(t, parts...)
	var in uploadTestInput
	files, err := decodeSubmission(c, &in)
	require.NoError(t, err)
	require.Equal(t, "00000000-0000-4000-8000-000000000001", in.ClientID)
	require.Equal(t, want, files)
	require.Nil(t, c.Request.MultipartForm)
}

func TestDecodeSubmissionInvalidForm(t *testing.T) {
	payload := uploadPart{"payload", "", []byte(`{"body":"ok"}`)}
	file := uploadPart{"files", "screen.png", uploadImages(t)[0].Data}
	for _, tc := range []struct {
		name  string
		parts []uploadPart
		want  error
	}{
		{"missing payload", []uploadPart{file}, errInvalid},
		{"duplicate payload", []uploadPart{payload, file, payload}, errInvalid},
		{"payload file", []uploadPart{{"payload", "body.json", payload.data}, file}, errInvalid},
		{"unknown field", []uploadPart{payload, file, {"extra", "", nil}}, errInvalid},
		{"no files", []uploadPart{payload}, errInvalid},
		{"text field as file", []uploadPart{payload, {"files", "", file.data}}, errInvalid},
		{"empty file", []uploadPart{payload, {"files", "empty.png", nil}}, errImageInvalid},
		{"fake file", []uploadPart{payload, file, {"files", "other.png", []byte("<svg/>")}}, errImageInvalid},
		{"too many", []uploadPart{payload, file, file, file, file, file}, errImageLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, err := decodeSubmission(uploadForm(t, tc.parts...), &uploadTestInput{})
			require.ErrorIs(t, err, tc.want)
			require.Nil(t, files)
		})
	}
	c := uploadForm(t, payload, file)
	c.Request.Header.Set("Content-Type", "multipart/form-data")
	_, err := decodeSubmission(c, &uploadTestInput{})
	require.ErrorIs(t, err, errInvalid)
	c = uploadForm(t, payload, file)
	c.Request.Body = io.NopCloser(io.LimitReader(c.Request.Body, c.Request.ContentLength-8))
	_, err = decodeSubmission(c, &uploadTestInput{})
	require.ErrorIs(t, err, errInvalid)
}

func TestDecodeSubmissionImageLimits(t *testing.T) {
	payload := uploadPart{"payload", "", []byte(`{"body":"ok"}`)}
	file := uploadPart{"files", "screen.png", uploadImages(t)[0].Data}
	// Insert a valid ancillary PNG chunk before IEND to reach exactly 5 MiB.
	chunk := make([]byte, maxImageBytes-len(file.data))
	binary.BigEndian.PutUint32(chunk, uint32(len(chunk)-12))
	copy(chunk[4:], "paDd")
	binary.BigEndian.PutUint32(chunk[len(chunk)-4:], crc32.ChecksumIEEE(chunk[4:len(chunk)-4]))
	end := len(file.data) - 12
	full := bytes.Join([][]byte{file.data[:end], chunk, file.data[end:]}, nil)
	c := uploadForm(t, payload, uploadPart{"files", "full.png", full})
	files, err := decodeSubmission(c, &uploadTestInput{})
	require.NoError(t, err)
	require.Len(t, files[0].Data, 5<<20)
	c = uploadForm(t, payload, uploadPart{"files", "large.png", append(full, 0)})
	c.Request.ContentLength = -1
	_, err = decodeSubmission(c, &uploadTestInput{})
	require.ErrorIs(t, err, errImageLimit)

	c = uploadForm(t, payload, file)
	c.Request.ContentLength = maxSubmissionBytes + 1
	_, err = decodeSubmission(c, &uploadTestInput{})
	require.ErrorIs(t, err, errImageLimit)
	c.Request.ContentLength = -1
	c.Request.Body = io.NopCloser(io.MultiReader(c.Request.Body, strings.NewReader(strings.Repeat("x", maxSubmissionBytes))))
	_, err = decodeSubmission(c, &uploadTestInput{})
	require.ErrorIs(t, err, errImageLimit)
}

func TestDecodeSubmissionImageContent(t *testing.T) {
	payload := uploadPart{"payload", "", []byte(`{"body":"ok"}`)}
	images := uploadImages(t)
	for _, f := range images {
		t.Run(f.ContentType, func(t *testing.T) {
			// Preserve the header while corrupting the end, including the second GIF frame.
			data := f.Data[:len(f.Data)-3]
			_, _, err := image.DecodeConfig(bytes.NewReader(data))
			require.NoError(t, err)
			c := uploadForm(t, payload, uploadPart{"files", "image", data})
			_, err = decodeSubmission(c, &uploadTestInput{})
			require.ErrorIs(t, err, errImageInvalid)
		})
	}
	for _, size := range [][2]uint16{{maxImageSide + 1, 1}, {8192, 8192}} {
		data := bytes.Clone(images[2].Data)
		binary.LittleEndian.PutUint16(data[6:], size[0])
		binary.LittleEndian.PutUint16(data[8:], size[1])
		c := uploadForm(t, payload, uploadPart{"files", "large.gif", data})
		_, err := decodeSubmission(c, &uploadTestInput{})
		require.ErrorIs(t, err, errImageLimit)
	}
}

func TestDecodeSubmissionAnimations(t *testing.T) {
	payload := uploadPart{"payload", "", []byte(`{"body":"ok"}`)}
	check := func(t *testing.T, data []byte, want error) {
		t.Helper()
		c := uploadForm(t, payload, uploadPart{"files", "animation", data})
		files, err := decodeSubmission(c, &uploadTestInput{})
		require.ErrorIs(t, err, want)
		if want == nil {
			require.Equal(t, data, files[0].Data)
		}
	}
	t.Run("GIF frame count", func(t *testing.T) {
		frame := image.NewPaletted(image.Rect(0, 0, 1, 1), color.Palette{color.Black, color.White})
		g := &gif.GIF{}
		for range maxAnimationFrames + 1 {
			g.Image = append(g.Image, frame)
			g.Delay = append(g.Delay, 1)
		}
		var buf bytes.Buffer
		require.NoError(t, gif.EncodeAll(&buf, g))
		check(t, buf.Bytes(), errImageLimit)
	})
	t.Run("WebP alpha and second frame", func(t *testing.T) {
		// Synthetic 4x2 animation with a separate alpha chunk in the first frame.
		data, err := base64.StdEncoding.DecodeString(
			"UklGRtwAAABXRUJQVlA4WAoAAAASAAAAAwAAAQAAQU5JTQYAAAAAAAAAAABBTk1GYgAAAAAAAAAAAAMAAAEAAGQAAAJBTFBI" +
				"CQAAAADIyIDIyMjIyABWUDggOAAAAFABAJ0BKgQAAgABQCYlqAAEdAAA/u53+kEhV+uDdSHp//9ww1r//Wh//7hhrX81b/1K" +
				"369D24AAQU5NRkYAAAAAAAAAAAADAAABAABkAAAAVlA4IC4AAAA0AQCdASoEAAIAAAAmJaAAA3AA/vtV4///Rxv/+jjf/9HG/9Lg//rV5Vesq6AA")
		require.NoError(t, err)
		check(t, data, nil)
		second := bytes.LastIndex(data, []byte("ANMF"))
		require.Positive(t, second)
		badBounds := bytes.Clone(data)
		badBounds[second+8] = 1
		check(t, badBounds, errImageInvalid)
		// Corrupt the VP8 key frame signature without changing the RIFF lengths.
		data[bytes.LastIndex(data, []byte("VP8 "))+11] = 0
		check(t, data, errImageInvalid)
	})
}
