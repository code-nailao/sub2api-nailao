package main

import (
	"bytes"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestModelHubIconIsAnOptionalFixedPNG(t *testing.T) {
	f := newCheckFixture(t)
	serveAsset := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		setup, err := prepare(f.getenv, checkState)
		if err != nil {
			t.Fatal(err)
		}
		defer setup.close()
		handler := setup.server.Handler()
		// Replacing the file after startup must not change the served image.
		if file := f.env["SOURCES_MODEL_HUB_ICON_FILE"]; file != "" {
			writeFile(t, file, "changed", 0600)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}
	const asset = "/ops-assets/model-hub.png"
	if got := serveAsset(asset); got.Code != 404 {
		t.Fatal("unexpected default icon")
	}
	file := filepath.Join(f.root, "operator.png")
	f.env["SOURCES_MODEL_HUB_ICON_FILE"] = file
	encode := func(width int) []byte {
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, 2))); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	var actualSize bytes.Buffer
	if err := png.Encode(&actualSize, image.NewNRGBA(image.Rect(0, 0, 2048, 1460))); err != nil {
		t.Fatal(err)
	}
	writeFile(t, file, actualSize.String(), 0600)
	if err := checkConfig(f.getenv); err != nil {
		t.Fatal("expected landscape icon rejected", err)
	}
	icon := encode(2)
	writeFile(t, file, string(icon), 0600)
	got := serveAsset(asset)
	if got.Code != 200 || got.Header().Get("Content-Type") != "image/png" || !bytes.Equal(got.Body.Bytes(), icon) {
		t.Fatal("fixed PNG not served from the validated snapshot")
	}
	for path, status := range map[string]int{"/ops-assets/creation-guide.js": 200, "/ops-assets/operator.png": 404} {
		writeFile(t, file, string(icon), 0600)
		if serveAsset(path).Code != status {
			t.Fatal("unexpected asset route", path)
		}
	}
	for _, invalid := range [][]byte{[]byte("<svg/>"), icon[:len(icon)-1], append(bytes.Clone(icon), 1), encode(2049), make([]byte, (1<<20)+1)} {
		writeFile(t, file, string(invalid), 0600)
		if err := checkConfig(f.getenv); err != startupError(errModelHubIcon) {
			t.Fatal("invalid icon accepted", err)
		}
	}
	writeFile(t, file, string(icon), 0600)
	link := filepath.Join(f.root, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{f.root, link, filepath.Join(f.root, "missing")} {
		f.env["SOURCES_MODEL_HUB_ICON_FILE"] = path
		if err := checkConfig(f.getenv); err != startupError(errModelHubIcon) {
			t.Fatal("invalid icon file accepted", err)
		}
	}
}
