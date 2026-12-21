package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/Wei-Shaw/sub2api/internal/pkg/servertiming"
)

// ImageDeliveryID 绑定对象存储和交付入口，凭据轮换、签名时效调整不改变身份。
func (s *S3ImageStorage) ImageDeliveryID() string {
	sum := sha256.Sum256([]byte(s.SourcesImageStoreID() + "\x00" + s.publicBaseURL))
	return hex.EncodeToString(sum[:])
}

// VerifyImageDelivery 只核验写入回执不明的对象。只有明确缺失才允许上层尝试条件补写。
func (s *S3ImageStorage) VerifyImageDelivery(ctx context.Context, key string, size int64, sha256Hex string) (url string, missing bool, err error) {
	if key == "" || size <= 0 || size == math.MaxInt64 || len(sha256Hex) != sha256.Size*2 {
		return "", false, errors.New("invalid image delivery receipt")
	}
	want, err := hex.DecodeString(sha256Hex)
	if err != nil {
		return "", false, errors.New("invalid image delivery digest")
	}

	defer servertiming.ObserveDependency(ctx, "s3")()
	obj, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: &s.bucket,
		Key:    &key,
	}, func(o *s3.Options) { o.RetryMaxAttempts = 1 })
	if err != nil {
		// NoSuchBucket 同样返回 404，不能只看 HTTP 状态。
		var resp interface{ HTTPStatusCode() int }
		var apiErr interface{ ErrorCode() string }
		if errors.As(err, &resp) && resp.HTTPStatusCode() == http.StatusNotFound && errors.As(err, &apiErr) {
			switch apiErr.ErrorCode() {
			case "NoSuchKey", "NotFound":
				return "", true, nil
			}
		}
		return "", false, fmt.Errorf("S3 GetObject: %w", err)
	}
	if obj.ContentRange != nil || (obj.ContentLength != nil && *obj.ContentLength != size) {
		_ = obj.Body.Close()
		return "", false, errors.New("unexpected image delivery length or range")
	}

	// 即使没有 Content-Length，也只多读一个字节，避免将相同前缀误判为完整对象。
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(obj.Body, size+1))
	if err = errors.Join(err, obj.Body.Close()); err != nil {
		return "", false, fmt.Errorf("read image delivery object: %w", err)
	}
	if n != size || !bytes.Equal(h.Sum(nil), want) {
		return "", false, errors.New("image delivery content mismatch")
	}
	url, err = s.SourcesImageURL(ctx, key, s.presignExpiry)
	return url, false, err
}

// SaveImageDeliveryIfMissing 仅在核验缺失后补写。冲突或回执不明均交还上层重新核验。
func (s *S3ImageStorage) SaveImageDeliveryIfMissing(ctx context.Context, key, contentType string, data []byte) (string, error) {
	if key == "" || len(data) == 0 {
		return "", errors.New("invalid image delivery object")
	}
	finish := servertiming.ObserveDependency(ctx, "s3")
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      &s.bucket,
		Key:         &key,
		Body:        bytes.NewReader(data),
		ContentType: &contentType,
		IfNoneMatch: aws.String("*"),
	}, func(o *s3.Options) { o.RetryMaxAttempts = 1 })
	finish()
	if err != nil {
		return "", fmt.Errorf("S3 PutObject: %w", err)
	}
	return s.SourcesImageURL(ctx, key, s.presignExpiry)
}
