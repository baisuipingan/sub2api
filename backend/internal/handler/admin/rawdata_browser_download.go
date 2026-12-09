package admin

import (
	"crypto/rand"
	"crypto/subtle"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

const rawdataDownloadCookie = "rawdata_download"
const rawdataDownloadGrantLifetime = time.Minute

type rawdataDownloadGrant struct {
	secret string
	file   *os.File
	timer  *time.Timer
}

func (h *RawdataHandler) PrepareBrowserDownload(c *gin.Context) {
	id := c.Param("id")
	manager := h.control.Manager()
	if manager == nil {
		rawdataBatchError(c, os.ErrNotExist)
		return
	}
	file, err := manager.OpenBatch(id)
	if err != nil {
		rawdataBatchError(c, err)
		return
	}
	middleware.SetAuditExtra(c, map[string]any{"batch_id": id})
	h.issueBrowserDownload(c, file)
}

// The grant holds the file open until the browser starts the download. S3
// cleanup can unlink an uploaded batch during this handoff.
func (h *RawdataHandler) issueBrowserDownload(c *gin.Context, file *os.File) {
	prefix, _, ok := strings.Cut(c.Request.URL.Path, "/admin/settings/rawdata/batches/")
	if !ok {
		_ = file.Close()
		response.InternalError(c, "无法生成采集文件下载链接")
		return
	}
	id := rand.Text()
	path := prefix + "/rawdata-download/" + id
	grant := &rawdataDownloadGrant{secret: rand.Text(), file: file}
	h.downloadMu.Lock()
	h.downloads[id] = grant
	grant.timer = time.AfterFunc(rawdataDownloadGrantLifetime, func() {
		h.downloadMu.Lock()
		pending := h.downloads[id]
		delete(h.downloads, id)
		h.downloadMu.Unlock()
		if pending != nil {
			_ = pending.file.Close()
		}
	})
	h.downloadMu.Unlock()
	http.SetCookie(c.Writer, &http.Cookie{
		Name: rawdataDownloadCookie, Value: grant.secret, Path: path,
		MaxAge: int(rawdataDownloadGrantLifetime.Seconds()), HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
	response.Success(c, gin.H{"grant_id": id})
}

func (h *RawdataHandler) BrowserDownload(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	cookie, err := c.Request.Cookie(rawdataDownloadCookie)
	if err != nil {
		response.Forbidden(c, "下载凭证已过期，请重新点击下载")
		return
	}
	id := c.Param("grant")
	h.downloadMu.Lock()
	grant := h.downloads[id]
	if grant == nil || subtle.ConstantTimeCompare([]byte(grant.secret), []byte(cookie.Value)) != 1 || !grant.timer.Stop() {
		h.downloadMu.Unlock()
		response.Forbidden(c, "下载凭证已过期，请重新点击下载")
		return
	}
	delete(h.downloads, id)
	h.downloadMu.Unlock()
	defer func() { _ = grant.file.Close() }()
	serveRawdataFile(c, grant.file)
}
