package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIOCopyBytesGracefullyFiltersInternalUpstreamHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	response := &http.Response{
		StatusCode: http.StatusOK,
		Header: http.Header{
			"Content-Length":                 {"999"},
			"Content-Type":                   {"application/json"},
			"X-New-Api-Version":              {"v1.3.37"},
			common.Claude2APIRequestIdHeader: {"claude2api-request-id"},
			"X-Upstream-Test-Header":         {"kept"},
			common.RequestIdKey:              {"upstream-request-id"},
		},
		Body: io.NopCloser(http.NoBody),
	}

	IOCopyBytesGracefully(context, response, []byte(`{"ok":true}`))

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, `{"ok":true}`, recorder.Body.String())
	assert.Equal(t, "application/json", recorder.Header().Get("Content-Type"))
	assert.Equal(t, "kept", recorder.Header().Get("X-Upstream-Test-Header"))
	assert.Equal(t, "11", recorder.Header().Get("Content-Length"))
	assert.Empty(t, recorder.Header().Get("X-New-Api-Version"))
	assert.Empty(t, recorder.Header().Get(common.Claude2APIRequestIdHeader))
	assert.Equal(t, "upstream-request-id", context.GetString(common.UpstreamRequestIdKey))
}
