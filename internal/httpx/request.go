package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

const defaultJSONBodyBytes = 16 * 1024

func BindJSON(c *gin.Context, dst any) bool {
	return BindJSONWithLimit(c, dst, defaultJSONBodyBytes)
}

func BindJSONWithLimit(c *gin.Context, dst any, maxBytes int) bool {
	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" {
		WriteError(c, http.StatusBadRequest, ErrorCodeInvalidRequest, "Content-Type must be application/json")
		return false
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, int64(maxBytes))
	decoder := json.NewDecoder(c.Request.Body)
	if err := decoder.Decode(dst); err != nil {
		writeJSONError(c, err)
		return false
	}

	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		writeJSONError(c, err)
		return false
	}

	if err := binding.Validator.ValidateStruct(dst); err != nil {
		writeJSONError(c, err)
		return false
	}
	return true
}

func writeJSONError(c *gin.Context, err error) {
	var sizeErr *http.MaxBytesError
	if errors.As(err, &sizeErr) {
		WriteError(c, http.StatusRequestEntityTooLarge, ErrorCodePayloadTooLarge, "Request body exceeds size limit")
		return
	}
	WriteError(c, http.StatusBadRequest, ErrorCodeInvalidRequest, "Invalid request body")
}
