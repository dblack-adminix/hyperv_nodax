package core

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// S3Config holds S3-compatible storage configuration
type S3Config struct {
	Enabled   bool
	Endpoint  string // e.g. https://s3api.3lab.pro or http://minio.local:9000
	Region    string // e.g. us-east-1 or ru-central1
	Bucket    string
	AccessKey string
	SecretKey string
	Prefix    string // optional path prefix inside bucket
}

// S3Uploader handles uploading files to S3-compatible storage (path-style, v4 signature)
type S3Uploader struct {
	config   S3Config
	endpoint string
	client   *http.Client
}

// NewS3Uploader creates a new S3 uploader from config
func NewS3Uploader(cfg S3Config) (*S3Uploader, error) {
	if cfg.Endpoint == "" || cfg.Bucket == "" || cfg.AccessKey == "" || cfg.SecretKey == "" {
		return nil, fmt.Errorf("S3: не заполнены обязательные поля (endpoint, bucket, access_key, secret_key)")
	}

	endpoint := strings.TrimRight(cfg.Endpoint, "/")
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		endpoint = "https://" + endpoint
	}
	// Normalize http:// to https:// to avoid 308 redirects from reverse proxies
	endpoint = strings.Replace(endpoint, "http://", "https://", 1)

	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}

	httpClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
		},
		Timeout: 0, // no timeout for large uploads
	}

	return &S3Uploader{
		config:   cfg,
		endpoint: endpoint,
		client:   httpClient,
	}, nil
}

// canonicalizeQueryString sorts query params and ensures %20 encoding (not +)
func canonicalizeQueryString(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	params := strings.Split(rawQuery, "&")
	sort.Strings(params)
	// Ensure spaces are %20, not +
	result := strings.Join(params, "&")
	return strings.ReplaceAll(result, "+", "%20")
}

// encodeS3Path URL-encodes each segment of an S3 key path, preserving slashes
func encodeS3Path(key string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// s3v4 helpers
func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

func sha256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// signV4 signs an HTTP request with AWS Signature V4
func (u *S3Uploader) signV4(req *http.Request, payloadHash string) {
	now := time.Now().UTC()
	datestamp := now.Format("20060102")
	amzDate := now.Format("20060102T150405Z")
	region := u.config.Region
	service := "s3"

	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	// Canonical request — must use encoded path for correct signature
	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	// Canonical query string: sort params, encode keys/values with %20 (not +)
	canonicalQueryString := canonicalizeQueryString(req.URL.RawQuery)

	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n",
		req.Host, payloadHash, amzDate)

	canonicalRequest := fmt.Sprintf("%s\n%s\n%s\n%s\n%s\n%s",
		req.Method, canonicalURI, canonicalQueryString,
		canonicalHeaders, signedHeaders, payloadHash)

	// String to sign
	credentialScope := fmt.Sprintf("%s/%s/%s/aws4_request", datestamp, region, service)
	stringToSign := fmt.Sprintf("AWS4-HMAC-SHA256\n%s\n%s\n%s",
		amzDate, credentialScope, sha256Hex([]byte(canonicalRequest)))

	// Signing key
	kDate := hmacSHA256([]byte("AWS4"+u.config.SecretKey), datestamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	kSigning := hmacSHA256(kService, "aws4_request")

	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		u.config.AccessKey, credentialScope, signedHeaders, signature)
	req.Header.Set("Authorization", authHeader)
}

// UploadFile uploads a local file to S3 bucket using path-style URL
func (u *S3Uploader) UploadFile(localPath string) (string, error) {
	file, err := os.Open(localPath)
	if err != nil {
		return "", fmt.Errorf("S3: не удалось открыть файл %s: %w", localPath, err)
	}
	defer file.Close()

	fi, err := file.Stat()
	if err != nil {
		return "", fmt.Errorf("S3: не удалось прочитать размер файла: %w", err)
	}

	fileName := filepath.Base(localPath)
	key := fileName
	if u.config.Prefix != "" {
		key = u.config.Prefix + "/" + fileName
	}

	// Path-style URL: endpoint/bucket/key (URL-encode each path segment)
	encodedKey := encodeS3Path(key)
	requestURL := fmt.Sprintf("%s/%s/%s", u.endpoint, u.config.Bucket, encodedKey)

	req, err := http.NewRequest("PUT", requestURL, file)
	if err != nil {
		return "", fmt.Errorf("S3: ошибка создания запроса: %w", err)
	}
	req.ContentLength = fi.Size()
	req.Header.Set("Content-Type", "application/octet-stream")

	// For streaming upload, use UNSIGNED-PAYLOAD
	u.signV4(req, "UNSIGNED-PAYLOAD")

	// Use client that does not auto-follow redirects
	noRedirectClient := &http.Client{
		Transport: u.client.Transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	resp, err := noRedirectClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("S3: ошибка сети при загрузке %s: %w", fileName, err)
	}
	defer resp.Body.Close()

	// Follow redirect: re-open file, re-sign, retry on new URL
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		location := resp.Header.Get("Location")
		if location != "" {
			resp.Body.Close()
			file.Close()

			file2, err2 := os.Open(localPath)
			if err2 != nil {
				return "", fmt.Errorf("S3: не удалось переоткрыть файл для редиректа: %w", err2)
			}
			defer file2.Close()

			req2, err2 := http.NewRequest("PUT", location, file2)
			if err2 != nil {
				return "", fmt.Errorf("S3: ошибка создания запроса (редирект): %w", err2)
			}
			req2.ContentLength = fi.Size()
			req2.Header.Set("Content-Type", "application/octet-stream")
			u.signV4(req2, "UNSIGNED-PAYLOAD")

			resp2, err2 := noRedirectClient.Do(req2)
			if err2 != nil {
				return "", fmt.Errorf("S3: ошибка сети при загрузке (редирект) %s: %w", fileName, err2)
			}
			defer resp2.Body.Close()

			if resp2.StatusCode >= 300 {
				body, _ := io.ReadAll(resp2.Body)
				return "", fmt.Errorf("S3: загрузка %s — HTTP %d: %s", fileName, resp2.StatusCode, string(body))
			}
			return key, nil
		}
	}

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("S3: загрузка %s — HTTP %d: %s", fileName, resp.StatusCode, string(body))
	}

	return key, nil
}

// s3ErrorResponse for parsing XML errors
type s3ErrorResponse struct {
	XMLName xml.Name `xml:"Error"`
	Code    string   `xml:"Code"`
	Message string   `xml:"Message"`
}

// s3ListResult for parsing ListObjectsV2 response
type s3ListResult struct {
	XMLName        xml.Name   `xml:"ListBucketResult"`
	Contents       []s3Object `xml:"Contents"`
	CommonPrefixes []s3Prefix `xml:"CommonPrefixes"`
	IsTruncated    bool       `xml:"IsTruncated"`
	NextToken      string     `xml:"NextContinuationToken"`
}

type s3Object struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	Size         int64  `xml:"Size"`
}

type s3Prefix struct {
	Prefix string `xml:"Prefix"`
}

// S3Object is an exported type for API responses
type S3Object struct {
	Key          string `json:"key"`
	LastModified string `json:"lastModified"`
	Size         int64  `json:"size"`
	IsDir        bool   `json:"isDir"`
}

// S3ListResponse is the response for ListObjects
type S3ListResponse struct {
	Objects     []S3Object `json:"objects"`
	Prefix      string     `json:"prefix"`
	IsTruncated bool       `json:"isTruncated"`
}

// ListObjects lists objects in the bucket with prefix and delimiter for folder browsing
func (u *S3Uploader) ListObjects(prefix string, delimiter string) (*S3ListResponse, error) {
	encodedPrefix := strings.ReplaceAll(url.QueryEscape(prefix), "+", "%20")
	listURL := fmt.Sprintf("%s/%s?list-type=2&prefix=%s&max-keys=1000",
		u.endpoint, u.config.Bucket, encodedPrefix)
	if delimiter != "" {
		listURL += "&delimiter=" + url.QueryEscape(delimiter)
	}

	req, err := http.NewRequest("GET", listURL, nil)
	if err != nil {
		return nil, fmt.Errorf("S3 list: ошибка запроса: %w", err)
	}
	u.signV4(req, sha256Hex([]byte("")))

	resp, err := u.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("S3 list: ошибка сети: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("S3 list: HTTP %d: %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("S3 list: ошибка чтения: %w", err)
	}

	var result s3ListResult
	if err := xml.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("S3 list: ошибка XML: %w", err)
	}

	var objects []S3Object
	// Add folders (common prefixes)
	for _, cp := range result.CommonPrefixes {
		name := cp.Prefix
		objects = append(objects, S3Object{Key: name, IsDir: true})
	}
	// Add files
	for _, obj := range result.Contents {
		if obj.Key == prefix {
			continue // skip the prefix itself
		}
		objects = append(objects, S3Object{
			Key:          obj.Key,
			LastModified: obj.LastModified,
			Size:         obj.Size,
			IsDir:        false,
		})
	}

	return &S3ListResponse{
		Objects:     objects,
		Prefix:      prefix,
		IsTruncated: result.IsTruncated,
	}, nil
}

// DeleteObject removes a single object (exported wrapper)
func (u *S3Uploader) DeleteObject(key string) error {
	return u.deleteObject(key)
}

// GetDownloadURL returns a direct URL for downloading an object (presigned-like, but we just proxy)
func (u *S3Uploader) GetObjectReader(key string) (io.ReadCloser, int64, string, error) {
	encodedKey := encodeS3Path(key)
	requestURL := fmt.Sprintf("%s/%s/%s", u.endpoint, u.config.Bucket, encodedKey)

	req, err := http.NewRequest("GET", requestURL, nil)
	if err != nil {
		return nil, 0, "", err
	}
	u.signV4(req, sha256Hex([]byte("")))

	resp, err := u.client.Do(req)
	if err != nil {
		return nil, 0, "", err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, 0, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	contentType := resp.Header.Get("Content-Type")
	return resp.Body, resp.ContentLength, contentType, nil
}

// CleanupOldFiles removes oldest files in the given prefix, keeping only maxKeep newest.
// prefix should be the full path prefix (e.g. "backups/serverh/VM_Name/")
func (u *S3Uploader) CleanupOldFiles(prefix string, maxKeep int) (int, error) {
	if maxKeep <= 0 {
		return 0, nil
	}

	// List all objects under prefix
	// Use PathEscape: QueryEscape encodes spaces as '+' but S3 requires '%20'
	encodedPrefix := strings.ReplaceAll(url.QueryEscape(prefix), "+", "%20")
	listURL := fmt.Sprintf("%s/%s?list-type=2&prefix=%s&max-keys=1000",
		u.endpoint, u.config.Bucket, encodedPrefix)

	req, err := http.NewRequest("GET", listURL, nil)
	if err != nil {
		return 0, fmt.Errorf("S3 cleanup: ошибка создания запроса: %w", err)
	}
	u.signV4(req, sha256Hex([]byte("")))

	resp, err := u.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("S3 cleanup: ошибка сети: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return 0, fmt.Errorf("S3 cleanup: HTTP %d: %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("S3 cleanup: ошибка чтения ответа: %w", err)
	}

	var result s3ListResult
	if err := xml.Unmarshal(body, &result); err != nil {
		return 0, fmt.Errorf("S3 cleanup: ошибка парсинга XML: %w", err)
	}

	// Filter backup archives
	var archives []s3Object
	for _, obj := range result.Contents {
		lower := strings.ToLower(obj.Key)
		if strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".7z") || strings.HasSuffix(lower, ".tar.zst") {
			archives = append(archives, obj)
		}
	}

	if len(archives) <= maxKeep {
		return 0, nil
	}

	// Sort by LastModified ascending (oldest first)
	for i := 0; i < len(archives)-1; i++ {
		for j := i + 1; j < len(archives); j++ {
			if archives[i].LastModified > archives[j].LastModified {
				archives[i], archives[j] = archives[j], archives[i]
			}
		}
	}

	// Delete oldest, keep maxKeep newest
	toDelete := archives[:len(archives)-maxKeep]
	deleted := 0
	for _, obj := range toDelete {
		if err := u.deleteObject(obj.Key); err != nil {
			continue
		}
		deleted++
	}

	return deleted, nil
}

// deleteObject removes a single object from S3
func (u *S3Uploader) deleteObject(key string) error {
	encodedKey := encodeS3Path(key)
	deleteURL := fmt.Sprintf("%s/%s/%s", u.endpoint, u.config.Bucket, encodedKey)

	req, err := http.NewRequest("DELETE", deleteURL, nil)
	if err != nil {
		return err
	}
	u.signV4(req, sha256Hex([]byte("")))

	noRedirectClient := &http.Client{
		Transport: u.client.Transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	resp, err := noRedirectClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// Follow redirect if needed (http->https)
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		location := resp.Header.Get("Location")
		if location != "" {
			resp.Body.Close()
			req2, _ := http.NewRequest("DELETE", location, nil)
			u.signV4(req2, sha256Hex([]byte("")))
			resp2, err := noRedirectClient.Do(req2)
			if err != nil {
				return err
			}
			resp2.Body.Close()
		}
	}

	return nil
}

// TestConnection checks if the S3 bucket is accessible
func (u *S3Uploader) TestConnection() error {
	// GET endpoint/bucket?list-type=2&max-keys=1 (ListObjectsV2)
	url := fmt.Sprintf("%s/%s?list-type=2&max-keys=1", u.endpoint, u.config.Bucket)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return fmt.Errorf("S3: ошибка создания запроса: %w", err)
	}

	u.signV4(req, sha256Hex([]byte("")))

	resp, err := u.client.Do(req)
	if err != nil {
		errStr := err.Error()
		if strings.Contains(errStr, "API port") || strings.Contains(errStr, "BadRequest") {
			return fmt.Errorf("Неверный endpoint! Для MinIO укажите S3 API порт (обычно 9000), а не порт веб-консоли. Пример: https://s3api.server.com")
		}
		return fmt.Errorf("S3 endpoint недоступен: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 200 {
		return nil
	}

	body, _ := io.ReadAll(resp.Body)
	var s3err s3ErrorResponse
	if xml.Unmarshal(body, &s3err) == nil && s3err.Message != "" {
		if strings.Contains(s3err.Message, "API port") {
			return fmt.Errorf("Неверный endpoint! Укажите S3 API URL, а не веб-консоль. Пример: https://s3api.server.com")
		}
		return fmt.Errorf("S3: %s — %s", s3err.Code, s3err.Message)
	}
	return fmt.Errorf("S3: HTTP %d — %s", resp.StatusCode, string(body))
}
