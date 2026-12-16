package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

// InvoiceObjectStore 返回当前备份桶的客户端和独立的发票目录，目录末尾不带斜杠。
func (s *BackupService) InvoiceObjectStore(ctx context.Context) (BackupObjectStore, string, error) {
	if s == nil || s.settingRepo == nil || s.encryptor == nil || s.storeFactory == nil {
		return nil, "", ErrBackupS3NotConfigured
	}

	// loadS3Config 会忽略读取错误，并在解密失败时尝试旧明文。发票存储须在
	// 这两种情况下都停止，仍使用备份原有的配置格式和解密器。
	raw, err := s.settingRepo.GetValue(ctx, settingKeyBackupS3Config)
	if errors.Is(err, ErrSettingNotFound) {
		return nil, "", ErrBackupS3NotConfigured
	}
	if err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(raw) == "" {
		return nil, "", ErrBackupS3NotConfigured
	}
	var cfg BackupS3Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, "", ErrBackupS3ConfigCorrupt
	}
	if !cfg.IsConfigured() || strings.TrimSpace(cfg.Bucket) == "" || strings.TrimSpace(cfg.AccessKeyID) == "" {
		return nil, "", ErrBackupS3NotConfigured
	}
	cfg.SecretAccessKey, err = s.encryptor.Decrypt(cfg.SecretAccessKey)
	if err != nil || strings.TrimSpace(cfg.SecretAccessKey) == "" {
		return nil, "", ErrBackupS3ConfigCorrupt
	}

	// getOrCreateStore 命中缓存时不比较配置，另一实例切换端点或桶后可能仍指向旧桶。
	store, err := s.storeFactory(ctx, &cfg)
	if err != nil {
		return nil, "", err
	}
	if store == nil {
		return nil, "", ErrBackupS3NotConfigured
	}
	return store, invoiceObjectPrefix(cfg.Prefix), nil
}

func invoiceObjectPrefix(backupPrefix string) string {
	// 与 buildS3Key 的默认目录和尾斜杠规则保持一致。S3 按字节区分其余前缀。
	backupPrefix = strings.TrimRight(backupPrefix, "/")
	if backupPrefix == "" {
		backupPrefix = "backups"
	}
	root := "invoice-files/"
	// S3 的生命周期规则按字符串前缀匹配，备份目录也可能占用发票根目录。
	if strings.HasPrefix(root, backupPrefix) || strings.HasPrefix(backupPrefix, root) {
		root = "billing-files/"
	}
	sum := sha256.Sum256([]byte(backupPrefix))
	return root + hex.EncodeToString(sum[:])
}
