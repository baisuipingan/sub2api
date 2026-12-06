package service

import (
	"net/url"
	"os"
	"strings"
)

func normalizeRawdataS3(cfg RawdataS3Config) RawdataS3Config {
	cfg.Endpoint = strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	cfg.Region = strings.TrimSpace(cfg.Region)
	if cfg.Region == "" {
		cfg.Region = "auto"
		if cfg.Endpoint == "" {
			cfg.Region = "us-east-1"
		}
	}
	cfg.Bucket = strings.TrimSpace(cfg.Bucket)
	cfg.Prefix = strings.Trim(strings.TrimSpace(cfg.Prefix), "/")
	if cfg.Prefix == "" {
		cfg.Prefix = "rawdata"
	}
	cfg.AccessKeyID = strings.TrimSpace(cfg.AccessKeyID)
	return cfg
}

func validRawdataS3(cfg RawdataS3Config) bool {
	if len(cfg.Bucket) < 3 || len(cfg.Bucket) > 63 || !rawdataS3Identifier(cfg.Bucket, "-.") ||
		cfg.Bucket[0] == '-' || cfg.Bucket[0] == '.' || strings.Contains(cfg.Bucket, "..") ||
		strings.HasSuffix(cfg.Bucket, "-") || strings.HasSuffix(cfg.Bucket, ".") {
		return false
	}
	if len(cfg.Region) == 0 || len(cfg.Region) > 64 || !rawdataS3Identifier(cfg.Region, "-") ||
		cfg.AccessKeyID == "" || len(cfg.AccessKeyID) > 256 || len(cfg.SecretAccessKey) > 4096 ||
		strings.ContainsAny(cfg.AccessKeyID+cfg.SecretAccessKey, "\r\n") || len(cfg.Prefix) > 256 {
		return false
	}
	for _, part := range strings.Split(cfg.Prefix, "/") {
		if part == "" || part == "." || part == ".." || !rawdataS3Identifier(part, "._-") {
			return false
		}
	}
	if cfg.Endpoint == "" {
		return true
	}
	if len(cfg.Endpoint) > 2048 {
		return false
	}
	endpoint, err := url.Parse(cfg.Endpoint)
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.Opaque != "" ||
		endpoint.ForceQuery || endpoint.RawQuery != "" || endpoint.Fragment != "" ||
		endpoint.Path != "" {
		return false
	}
	return endpoint.Scheme == "https" || (endpoint.Scheme == "http" && RawdataS3PrivateHostAllowed(endpoint.Hostname()))
}

func rawdataS3Identifier(value, punctuation string) bool {
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && !strings.ContainsRune(punctuation, r) {
			return false
		}
	}
	return true
}

// RawdataS3PrivateHostAllowed reports operator-approved private S3 endpoints such as MinIO.
func RawdataS3PrivateHostAllowed(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	for candidate := range strings.SplitSeq(os.Getenv("GATEWAY_RAWDATA_S3_PRIVATE_HOSTS"), ",") {
		if strings.TrimSuffix(strings.ToLower(strings.TrimSpace(candidate)), ".") == host && host != "" {
			return true
		}
	}
	return false
}
