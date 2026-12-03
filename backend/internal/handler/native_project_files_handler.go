package handler

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type NativeProjectFilesHandler struct {
	files *service.NativeProjectFilesService
}

func NewNativeProjectFilesHandler(files *service.NativeProjectFilesService) *NativeProjectFilesHandler {
	return &NativeProjectFilesHandler{files: files}
}

func nativeProjectFilesSubject(c *gin.Context) (int64, string, bool) {
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Authentication required")
		return 0, "", false
	}
	id := c.Param("id")
	if response.ErrorFrom(c, service.ValidateNativeProjectFileIdentity(subject.UserID, id)) {
		return 0, "", false
	}
	return subject.UserID, id, true
}

func (h *NativeProjectFilesHandler) ListFiles(c *gin.Context) {
	userID, id, ok := nativeProjectFilesSubject(c)
	if !ok {
		return
	}
	files, err := h.files.List(c.Request.Context(), userID, id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, files)
	}
}

func (h *NativeProjectFilesHandler) GetFile(c *gin.Context) {
	userID, id, ok := nativeProjectFilesSubject(c)
	if !ok {
		return
	}
	release, err := h.files.AcquireIO()
	if response.ErrorFrom(c, err) {
		return
	}
	defer release()
	file, data, err := h.files.Get(c.Request.Context(), userID, id, c.Param("version"))
	if response.ErrorFrom(c, err) {
		return
	}
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(file.Path)}))
	c.Header("Content-Length", strconv.FormatInt(file.Bytes, 10))
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	c.Header("X-Content-SHA256", file.SHA256)
	c.Data(http.StatusOK, "application/octet-stream", data)
}

func (h *NativeProjectFilesHandler) PutFiles(c *gin.Context) {
	userID, id, ok := nativeProjectFilesSubject(c)
	if !ok {
		return
	}
	release, err := h.files.AcquireIO()
	if response.ErrorFrom(c, err) {
		return
	}
	defer release()
	deadline := time.Now().Add(120 * time.Second)
	bounded := httputil.LimitRequestBodyReadDeadline(c.Request, deadline)
	controller := http.NewResponseController(c.Writer)
	if !bounded {
		_ = controller.SetReadDeadline(deadline)
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.NativeProjectFileBatchMaxBytes+(1<<20))
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		if httputil.IsRequestBodyReadTimeout(err) {
			response.ErrorWithDetails(c, http.StatusRequestTimeout, "项目文件上传超时，请重试。", "NATIVE_PROJECT_FILE_UPLOAD_TIMEOUT", nil)
			return
		}
		if middleware.RejectRequestBodyReadError(c, "handler.native_project_files", err) {
			return
		}
		errToUser := service.ErrNativeProjectFileInvalid
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) || errors.Is(err, multipart.ErrMessageTooLarge) {
			errToUser = service.ErrNativeProjectFileSize
		}
		response.ErrorFrom(c, errToUser)
		return
	}
	if bounded {
		httputil.LimitRequestBodyReadDeadline(c.Request, time.Time{})
	} else {
		_ = controller.SetReadDeadline(time.Time{})
	}
	defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
	revision, changes, err := parseNativeProjectFileForm(c.Request.MultipartForm)
	if response.ErrorFrom(c, err) {
		return
	}
	manifest, err := h.files.Put(c.Request.Context(), userID, id, revision, changes)
	if !response.ErrorFrom(c, err) {
		response.Success(c, manifest)
	}
}

var nativeProjectFilePart = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,31}$`)

type nativeProjectFileManifestInput struct {
	BaseRevision *int64                         `json:"base_revision"`
	Changes      []nativeProjectFileChangeInput `json:"changes"`
}

type nativeProjectFileChangeInput struct {
	Path      string  `json:"path"`
	Kind      string  `json:"kind"`
	VersionID *string `json:"version_id"`
	SHA256    *string `json:"sha256"`
	Bytes     *int64  `json:"bytes"`
	MIME      *string `json:"mime"`
	Field     *string `json:"field"`
}

func parseNativeProjectFileForm(form *multipart.Form) (int64, []service.NativeProjectFileChange, error) {
	manifest := form.Value["manifest"]
	if len(form.Value) != 1 || len(manifest) != 1 || len(manifest[0]) > service.NativeProjectFileManifestBytes {
		return 0, nil, service.ErrNativeProjectFileInvalid
	}
	decoder := json.NewDecoder(strings.NewReader(manifest[0]))
	decoder.DisallowUnknownFields()
	var input nativeProjectFileManifestInput
	if decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF || input.BaseRevision == nil || input.Changes == nil {
		return 0, nil, service.ErrNativeProjectFileInvalid
	}
	if len(input.Changes) > service.NativeProjectFileBatchMaxCount {
		return 0, nil, service.ErrNativeProjectFileQuota
	}
	changes := make([]service.NativeProjectFileChange, 0, len(input.Changes))
	files := make(map[string]bool, len(form.File))
	var total int64
	for _, change := range input.Changes {
		file := service.NativeProjectFileChange{Kind: change.Kind, NativeProjectFile: service.NativeProjectFile{Path: change.Path}}
		switch change.Kind {
		case "delete":
			if change.Field != nil || change.VersionID != nil || change.SHA256 != nil || change.Bytes != nil || change.MIME != nil {
				return 0, nil, service.ErrNativeProjectFileInvalid
			}
		case "write":
			if change.Field == nil || *change.Field == "manifest" || !nativeProjectFilePart.MatchString(*change.Field) || files[*change.Field] ||
				change.VersionID == nil || change.SHA256 == nil || change.Bytes == nil || change.MIME == nil {
				return 0, nil, service.ErrNativeProjectFileInvalid
			}
			parts := form.File[*change.Field]
			if len(parts) != 1 || parts[0].Size != *change.Bytes {
				return 0, nil, service.ErrNativeProjectFileInvalid
			}
			if *change.Bytes < 0 || *change.Bytes > service.NativeProjectFileMaxBytes || *change.Bytes > service.NativeProjectFileBatchMaxBytes-total {
				return 0, nil, service.ErrNativeProjectFileSize
			}
			total += *change.Bytes
			files[*change.Field] = true
			file.NativeProjectFile = service.NativeProjectFile{Path: change.Path, VersionID: *change.VersionID, SHA256: *change.SHA256,
				Bytes: *change.Bytes, MIME: *change.MIME}
			file.Open = func() (io.ReadCloser, error) { return parts[0].Open() }
		default:
			return 0, nil, service.ErrNativeProjectFileInvalid
		}
		changes = append(changes, file)
	}
	if len(files) != len(form.File) {
		return 0, nil, service.ErrNativeProjectFileInvalid
	}
	return *input.BaseRevision, changes, nil
}
