package devicecard

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBatchLimit(t *testing.T) {
	var rows []string
	for i := 0; i < 51; i++ {
		rows = append(rows, fmt.Sprintf(`{"device_id":"d%d"}`, i))
	}
	for _, n := range []int{0, 1, 50, 51} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"devices":[`+strings.Join(rows[:n], ",")+`]}`))
		_, ok := Decode(httptest.NewRecorder(), req)
		if ok != (n > 0 && n <= 50) {
			t.Fatal(n)
		}
	}
}
