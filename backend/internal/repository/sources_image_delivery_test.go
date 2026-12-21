//go:build unit

package repository

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/pkg/servertiming"
)

const imageDeliveryKey = "images/result.png"

// 只替换 SDK 的 HTTP 出口，保留请求序列化、错误解析和签名，不读取本机配置。
type imageDeliveryHTTP func(*http.Request) (*http.Response, error)

func (f imageDeliveryHTTP) Do(r *http.Request) (*http.Response, error) { return f(r) }

func newImageDeliveryStore(t *testing.T, do imageDeliveryHTTP) *S3ImageStorage {
	t.Helper()
	return &S3ImageStorage{
		bucket:        "test-images",
		presignExpiry: 2 * time.Hour,
		client: s3.New(s3.Options{
			Region:                     "auto",
			BaseEndpoint:               aws.String("https://objects.invalid"),
			UsePathStyle:               true,
			Credentials:                credentials.NewStaticCredentialsProvider("test-id", "test-only", ""),
			RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
			HTTPClient: imageDeliveryHTTP(func(r *http.Request) (*http.Response, error) {
				require.NotNil(t, do, "unexpected S3 call")
				require.Equal(t, "/test-images/"+imageDeliveryKey, r.URL.Path)
				return do(r)
			}),
		}),
	}
}

func imageDeliveryError(status int, code string) *http.Response {
	w := httptest.NewRecorder()
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, "<Error><Code>%s</Code></Error>", code)
	return w.Result()
}

func requireImageDeliveryPresign(t *testing.T, link string) {
	t.Helper()
	u, err := url.Parse(link)
	require.NoError(t, err)
	require.Equal(t, "/test-images/"+imageDeliveryKey, u.Path)
	require.Equal(t, "7200", u.Query().Get("X-Amz-Expires"))
	require.NotEmpty(t, u.Query().Get("X-Amz-Signature"))
}

func TestImageDeliveryID(t *testing.T) {
	s := newImageDeliveryStore(t, nil)
	id := s.ImageDeliveryID()
	require.Regexp(t, "^[a-f0-9]{64}$", id)
	options := s.client.Options()
	options.Credentials = credentials.NewStaticCredentialsProvider("rotated-id", "rotated-test-only", "")
	s.client = s3.New(options)
	s.presignExpiry = time.Hour
	require.Equal(t, id, s.ImageDeliveryID())

	s.publicBaseURL = "https://assets.invalid"
	publicID := s.ImageDeliveryID()
	require.NotEqual(t, id, publicID)
	s.publicBaseURL += "/other"
	require.NotEqual(t, publicID, s.ImageDeliveryID())
	s.publicBaseURL = ""
	s.bucket = "other-images"
	require.NotEqual(t, id, s.ImageDeliveryID())
	s.bucket = "test-images"
	options.BaseEndpoint = aws.String("https://other.invalid")
	s.client = s3.New(options)
	require.NotEqual(t, id, s.ImageDeliveryID())
}

func TestImageDeliveryVerifyContent(t *testing.T) {
	const payload = "synthetic"
	const size = int64(len(payload))
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))
	for _, tc := range []struct {
		name   string
		body   io.Reader
		header http.Header
		ok     bool
	}{
		{"complete", strings.NewReader(payload), http.Header{"Content-Length": {"9"}}, true},
		{"chunked", iotest.OneByteReader(strings.NewReader(payload)), nil, true},
		{"wrong bytes", strings.NewReader("different"), http.Header{"X-Amz-Meta-Sha256": {digest}}, false},
		{"too short", strings.NewReader("short"), nil, false},
		{"wrong header", strings.NewReader(payload), http.Header{"Content-Length": {"10"}}, false},
		{"partial", strings.NewReader(payload), http.Header{"Content-Range": {"bytes 0-8/10"}}, false},
		{"read error", io.MultiReader(strings.NewReader(payload), iotest.ErrReader(io.ErrUnexpectedEOF)), nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newImageDeliveryStore(t, func(r *http.Request) (*http.Response, error) {
				require.Equal(t, http.MethodGet, r.Method)
				require.Empty(t, r.Header.Get("Range"))
				return &http.Response{StatusCode: http.StatusOK, Header: tc.header, Body: io.NopCloser(tc.body)}, nil
			})
			ctx := servertiming.WithCollector(t.Context(), servertiming.New(time.Now()))
			link, missing, err := s.VerifyImageDelivery(ctx, imageDeliveryKey, size, digest)
			require.Contains(t, servertiming.HeaderValue(ctx, time.Now(), ""), "dep_s3;")
			require.False(t, missing)
			if !tc.ok {
				require.Error(t, err)
				require.Empty(t, link)
				return
			}
			require.NoError(t, err)
			requireImageDeliveryPresign(t, link)
		})
	}
}

func TestImageDeliveryVerifyBoundedRead(t *testing.T) {
	const prefix = "image"
	body := strings.NewReader(prefix + " additional bytes")
	s := newImageDeliveryStore(t, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
	})
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(prefix)))
	link, missing, err := s.VerifyImageDelivery(t.Context(), imageDeliveryKey, int64(len(prefix)), digest)
	require.Error(t, err)
	require.False(t, missing)
	require.Empty(t, link)
	require.Equal(t, len(prefix)+1, int(body.Size())-body.Len())
}

func TestImageDeliveryVerifyInvalidReceipt(t *testing.T) {
	s := newImageDeliveryStore(t, nil)
	for _, tc := range []struct {
		size   int64
		digest string
	}{
		{0, strings.Repeat("0", 64)},
		{-1, strings.Repeat("0", 64)},
		{math.MaxInt64, strings.Repeat("0", 64)},
		{1, "short"},
		{1, strings.Repeat("z", 64)},
	} {
		link, missing, err := s.VerifyImageDelivery(t.Context(), imageDeliveryKey, tc.size, tc.digest)
		require.Error(t, err)
		require.False(t, missing)
		require.Empty(t, link)
	}
}

func TestImageDeliveryVerifyErrors(t *testing.T) {
	for _, tc := range []struct {
		status  int
		code    string
		missing bool
	}{
		{404, "NoSuchKey", true},
		{404, "NotFound", true},
		{404, "NoSuchBucket", false},
		{404, "UnknownError", false},
		{403, "AccessDenied", false},
		{403, "NoSuchKey", false},
		{408, "RequestTimeout", false},
	} {
		t.Run(fmt.Sprintf("%d-%s", tc.status, tc.code), func(t *testing.T) {
			s := newImageDeliveryStore(t, func(r *http.Request) (*http.Response, error) {
				require.Equal(t, http.MethodGet, r.Method)
				return imageDeliveryError(tc.status, tc.code), nil
			})
			link, missing, err := s.VerifyImageDelivery(t.Context(), imageDeliveryKey, 1, strings.Repeat("0", 64))
			require.Empty(t, link)
			require.Equal(t, tc.missing, missing)
			if tc.missing {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	s := newImageDeliveryStore(t, nil)
	link, missing, err := s.VerifyImageDelivery(ctx, imageDeliveryKey, 1, strings.Repeat("0", 64))
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.False(t, missing)
	require.Empty(t, link)
}

func TestImageDeliverySaveIfMissing(t *testing.T) {
	const payload = "synthetic"
	for _, tc := range []struct {
		status int
		code   string
		public bool
	}{
		{200, "", true},
		{200, "", false},
		{412, "PreconditionFailed", false},
		{409, "ConditionalRequestConflict", false},
		{503, "ServiceUnavailable", false},
	} {
		t.Run(fmt.Sprintf("%d-public=%t", tc.status, tc.public), func(t *testing.T) {
			calls := 0
			s := newImageDeliveryStore(t, func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, http.MethodPut, r.Method)
				require.Equal(t, "*", r.Header.Get("If-None-Match"))
				require.Equal(t, "image/png", r.Header.Get("Content-Type"))
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Equal(t, payload, string(body))
				if tc.status != http.StatusOK {
					return imageDeliveryError(tc.status, tc.code), nil
				}
				return httptest.NewRecorder().Result(), nil
			})
			if tc.public {
				s.publicBaseURL = "https://assets.invalid"
			}
			ctx := servertiming.WithCollector(t.Context(), servertiming.New(time.Now()))
			link, err := s.SaveImageDeliveryIfMissing(ctx, imageDeliveryKey, "image/png", []byte(payload))
			require.Equal(t, 1, calls)
			require.Contains(t, servertiming.HeaderValue(ctx, time.Now(), ""), "dep_s3;")
			if tc.status != http.StatusOK {
				require.Error(t, err)
				require.Empty(t, link)
				return
			}
			require.NoError(t, err)
			if tc.public {
				require.Equal(t, s.publicBaseURL+"/"+imageDeliveryKey, link)
			} else {
				requireImageDeliveryPresign(t, link)
			}
		})
	}
}

func TestImageDeliveryLostWriteReceipt(t *testing.T) {
	data := []byte("synthetic image")
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	var stored []byte
	var methods []string
	s := newImageDeliveryStore(t, func(r *http.Request) (*http.Response, error) {
		methods = append(methods, r.Method)
		switch r.Method {
		case http.MethodGet:
			if stored == nil {
				return imageDeliveryError(http.StatusNotFound, "NoSuchKey"), nil
			}
			w := httptest.NewRecorder()
			_, _ = w.Write(stored)
			return w.Result(), nil
		case http.MethodPut:
			require.Equal(t, "*", r.Header.Get("If-None-Match"))
			require.Nil(t, stored, "unexpected repeated upload")
			var err error
			stored, err = io.ReadAll(r.Body)
			require.NoError(t, err)
			return nil, context.DeadlineExceeded // 已写入，但没有收到回执。
		default:
			t.Fatalf("unexpected method %s", r.Method)
			return nil, nil
		}
	})
	s.publicBaseURL = "https://assets.invalid"
	link, missing, err := s.VerifyImageDelivery(t.Context(), imageDeliveryKey, int64(len(data)), digest)
	require.NoError(t, err)
	require.True(t, missing)
	require.Empty(t, link)

	link, err = s.SaveImageDeliveryIfMissing(t.Context(), imageDeliveryKey, "image/png", data)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Empty(t, link)

	link, missing, err = s.VerifyImageDelivery(t.Context(), imageDeliveryKey, int64(len(data)), digest)
	require.NoError(t, err)
	require.False(t, missing)
	require.Equal(t, s.publicBaseURL+"/"+imageDeliveryKey, link)
	require.Equal(t, []string{"GET", "PUT", "GET"}, methods)
}
