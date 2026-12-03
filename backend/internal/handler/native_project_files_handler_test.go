package handler

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestNativeProjectFilesMultipart(t *testing.T) {
	const write = `{"path":"src/readme.txt","kind":"write","version_id":"438acaaf-16ef-47a2-8526-f2876c33bcd0","bytes":0,"sha256":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855","mime":"text/plain","field":"file_0"}`
	empty := nativeProjectFileForm(t, `{"base_revision":0,"changes":[`+write+`]}`, "")
	revision, changes, err := parseNativeProjectFileForm(empty)
	require.NoError(t, err)
	require.Zero(t, revision)
	require.Len(t, changes, 1)
	require.Zero(t, changes[0].Bytes)
	r, err := changes[0].Open()
	require.NoError(t, err)
	defer func() { _ = r.Close() }()
	body, err := io.ReadAll(r)
	require.NoError(t, err)
	require.Empty(t, body)
	dup := nativeProjectFileForm(t, `{"base_revision":0,"changes":[`+write+`,`+write+`]}`, "")
	_, _, err = parseNativeProjectFileForm(dup)
	require.ErrorIs(t, err, service.ErrNativeProjectFileInvalid)
	sizeMismatch := nativeProjectFileForm(t, `{"base_revision":0,"changes":[`+write+`]}`, "x")
	_, _, err = parseNativeProjectFileForm(sizeMismatch)
	require.ErrorIs(t, err, service.ErrNativeProjectFileInvalid)
	missingRevision := nativeProjectFileForm(t, `{"changes":[`+write+`]}`, "")
	_, _, err = parseNativeProjectFileForm(missingRevision)
	require.ErrorIs(t, err, service.ErrNativeProjectFileInvalid)
}

func nativeProjectFileForm(t *testing.T, manifest, body string) *multipart.Form {
	t.Helper()
	var request bytes.Buffer
	form := multipart.NewWriter(&request)
	require.NoError(t, form.WriteField("manifest", manifest))
	part, err := form.CreateFormFile("file_0", "excerpt.txt")
	require.NoError(t, err)
	_, err = io.Copy(part, strings.NewReader(body))
	require.NoError(t, err)
	require.NoError(t, form.Close())
	req := httptest.NewRequest("PUT", "/workbench/native-projects/id/files", &request)
	req.Header.Set("Content-Type", form.FormDataContentType())
	require.NoError(t, req.ParseMultipartForm(1024))
	t.Cleanup(func() { require.NoError(t, req.MultipartForm.RemoveAll()) })
	return req.MultipartForm
}
