//go:build embed || unit

package web

import (
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Vite emits content-hashed filenames under assets/, so the backend can apply
// immutable caching without relying on a reverse proxy to classify paths.
const staticAssetsCacheControl = "public, max-age=31536000, immutable"

const officeWorkerCSP = "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'; base-uri 'none'; object-src 'none'; frame-ancestors 'none'"
const isolatedWorkerCSP = "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'none'; base-uri 'none'; object-src 'none'"

// 浏览器原生 HTML 交互预览与自动化测试沙箱宿主：
// 1. 服务端响应头强制 sandbox allow-scripts allow-forms（绝不含 allow-same-origin），无论通过 iframe 还是直接访问都处于 null Opaque Origin，无法读取主站 Cookie/凭证/DOM；
// 2. connect-src/frame-src/form-action/base-uri 全部置为 'none'，img/media/font 仅限 data:/blob:，彻底封死外联、真实表单提交与数据外泄；
// 3. 放行内联脚本、ES Module Blob、内联样式与 JS 表单 submit 事件，释放原生浏览器 DOM/CSS/Dialog/Form/WebAudio/Canvas 完整能力。
const workbenchSandboxPath = "workbench-sandbox.html"
const workbenchSandboxCSP = "sandbox allow-scripts allow-forms; default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' blob: data:; style-src 'unsafe-inline' blob: data:; img-src data: blob:; media-src data: blob:; font-src data: blob:; connect-src 'none'; object-src 'none'; frame-src 'none'; child-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"

var officeRuntimeAssetPath = regexp.MustCompile(`^assets/native-office-[0-9a-f]{16}/[^/]+\.(mjs|wasm|zip|whl|json|txt)$`)
var officeWorkerAssetPath = regexp.MustCompile(`^assets/native-office\.worker-[A-Za-z0-9_-]{8}\.js$`)
var codeWorkerAssetPath = regexp.MustCompile(`^assets/native-code\.worker-[A-Za-z0-9_-]{8}\.js$`)
var htmlPreviewWorkerAssetPath = regexp.MustCompile(`^assets/html-preview\.worker-[A-Za-z0-9_-]{8}\.js$`)
var codeWasmAssetPath = regexp.MustCompile(`^assets/quickjs-[A-Za-z0-9_-]{8}\.wasm$`)
var webValidationWorkerAssetPath = regexp.MustCompile(`^assets/web-project-validation\.worker-[A-Za-z0-9_-]{8}\.js$`)
var webValidationWasmAssetPath = regexp.MustCompile(`^assets/esbuild-[A-Za-z0-9_-]{8}\.wasm$`)

// isFingerprintedEmbeddedAssetPath reports whether a cleaned URL path refers to
// a Vite asset whose filename contains the default eight-character build hash.
func isFingerprintedEmbeddedAssetPath(cleanPath string) bool {
	cleanPath = strings.TrimPrefix(cleanPath, "/")
	if officeRuntimeAssetPath.MatchString(cleanPath) {
		return true
	}
	if !strings.HasPrefix(cleanPath, "assets/") {
		return false
	}

	filename := path.Base(cleanPath)
	extension := path.Ext(filename)
	stem := strings.TrimSuffix(filename, extension)
	const fingerprintLength = 8
	delimiterIndex := len(stem) - fingerprintLength - 1
	if extension == "" || delimiterIndex < 1 || stem[delimiterIndex] != '-' {
		return false
	}

	// Vite hashes use URL-safe characters and are stable for immutable caching.
	fingerprint := stem[delimiterIndex+1:]
	for _, char := range fingerprint {
		if (char >= 'a' && char <= 'z') ||
			(char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') ||
			char == '_' || char == '-' {
			continue
		}
		return false
	}
	return true
}

func applyRuntimeWorkerHeaders(header http.Header, cleanPath string) {
	switch {
	case cleanPath == workbenchSandboxPath:
		header.Set("Content-Security-Policy", workbenchSandboxCSP)
		header.Set("X-Frame-Options", "SAMEORIGIN")
	case officeWorkerAssetPath.MatchString(cleanPath):
		header.Set("Content-Security-Policy", officeWorkerCSP)
	case codeWorkerAssetPath.MatchString(cleanPath), htmlPreviewWorkerAssetPath.MatchString(cleanPath), webValidationWorkerAssetPath.MatchString(cleanPath):
		header.Set("Content-Security-Policy", isolatedWorkerCSP)
	}
}

func isBundledRuntimeAsset(cleanPath string) bool {
	return cleanPath == workbenchSandboxPath ||
		codeWorkerAssetPath.MatchString(cleanPath) || codeWasmAssetPath.MatchString(cleanPath) ||
		htmlPreviewWorkerAssetPath.MatchString(cleanPath) ||
		webValidationWorkerAssetPath.MatchString(cleanPath) || webValidationWasmAssetPath.MatchString(cleanPath) ||
		officeWorkerAssetPath.MatchString(cleanPath) ||
		officeRuntimeAssetPath.MatchString(strings.TrimSuffix(cleanPath, ".gz"))
}

func acceptOfficeGzip(value string) bool {
	for _, encoding := range strings.Split(value, ",") {
		name, parameters, _ := strings.Cut(encoding, ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		if parameters == "" {
			return true
		}
		key, quality, _ := strings.Cut(parameters, "=")
		weight, err := strconv.ParseFloat(strings.TrimSpace(quality), 64)
		return strings.EqualFold(strings.TrimSpace(key), "q") && err == nil && weight > 0 && weight <= 1
	}
	return false
}

func serveCompressedOfficeAsset(w http.ResponseWriter, r *http.Request, dist fs.FS, asset string) bool {
	extension := path.Ext(asset)
	if !officeRuntimeAssetPath.MatchString(asset) || (extension != ".wasm" && extension != ".mjs" && extension != ".json") {
		return false
	}
	w.Header().Add("Vary", "Accept-Encoding")
	if !acceptOfficeGzip(strings.Join(r.Header.Values("Accept-Encoding"), ",")) {
		return false
	}
	file, err := dist.Open(asset + ".gz")
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	reader, seekable := file.(io.ReadSeeker)
	if err != nil || !seekable {
		return false
	}
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Content-Type", mime.TypeByExtension(extension))
	http.ServeContent(w, r, path.Base(asset), info.ModTime(), reader)
	return true
}

// applyStaticAssetCacheHeaders sets Cache-Control for long-cacheable static paths.
// index.html / SPA routes must keep no-cache and are not handled here.
func applyStaticAssetCacheHeaders(header http.Header, cleanPath string) {
	if header == nil || !isFingerprintedEmbeddedAssetPath(cleanPath) {
		return
	}
	header.Set("Cache-Control", staticAssetsCacheControl)
}
