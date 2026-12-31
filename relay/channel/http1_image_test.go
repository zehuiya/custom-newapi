package channel

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
)

func TestHTTP1ImageThreshold(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	body, err := common.CreateBodyStorage([]byte("12345678"))
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	c.Set(common.KeyBodyStorage, body)
	if _, err := body.Seek(3, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		image            bool
		length, minBytes int64
		want             bool
	}{
		{true, 8, 0, false},
		{true, 8, -1, false},
		{false, 9, 8, false},
		{true, 7, 8, false},
		{true, 8, 8, true},
		{true, -1, 8, true},
		{true, 0, 9, false},
	} {
		common.SetContextKey(c, constant.ContextKeyRequestHasImage, tc.image)
		if got := useHTTP1ForImage(c, &http.Request{ContentLength: tc.length}, tc.minBytes); got != tc.want {
			t.Errorf("got %v for %+v", got, tc)
		}
	}
	if pos, err := body.Seek(0, io.SeekCurrent); err != nil || pos != 3 {
		t.Fatalf("upload cursor moved: %d, %v", pos, err)
	}
}
