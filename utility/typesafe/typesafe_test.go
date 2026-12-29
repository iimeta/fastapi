package typesafe

import (
	"bytes"
	"compress/gzip"
	"errors"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

const valid = `{"model":"jev-latest","state":"hi","questions":{"q":{"type":"noul","criteria":null}}}`

func gz(data []byte) []byte {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, _ = w.Write(data)
	_ = w.Close()
	return buf.Bytes()
}

func zs(data []byte, opts ...zstd.EOption) []byte {
	var buf bytes.Buffer
	w, _ := zstd.NewWriter(&buf, opts...)
	_, _ = w.Write(data)
	_ = w.Close()
	return buf.Bytes()
}

func status(err error) int {
	var e *RequestError
	if errors.As(err, &e) {
		return e.Status
	}
	if err != nil {
		return -1
	}
	return 200
}

func TestDecodeBody(t *testing.T) {

	data := []byte(valid)

	for _, c := range []struct {
		name     string
		encoding []string
		body     []byte
		want     int
	}{
		{"none", nil, data, 200},
		{"identity", []string{"identity"}, data, 200},
		{"gzip", []string{"gzip"}, gz(data), 200},
		{"x-gzip", []string{"X-GZIP"}, gz(data), 200},
		{"zstd", []string{"zstd"}, zs(data), 200},
		{"corrupt gzip", []string{"gzip"}, []byte("not gzip"), 400},
		{"truncated gzip", []string{"gzip"}, gz(data)[:30], 400},
		{"corrupt zstd", []string{"zstd"}, []byte("not zstd"), 400},
		{"truncated zstd", []string{"zstd"}, zs(data)[:20], 400},
		{"window too large", []string{"zstd"}, zs(bytes.Repeat([]byte("0123456789abcdef"), 1<<20), zstd.WithWindowSize(16<<20)), 400},
		{"br", []string{"br"}, data, 415},
		{"two layers", []string{"gzip, zstd"}, data, 415},
		{"two headers", []string{"gzip", "gzip"}, data, 415},
		{"max size", nil, bytes.Repeat([]byte("a"), MaxBodySize), 200},
		{"over max size", nil, bytes.Repeat([]byte("a"), MaxBodySize+1), 413},
		{"max size zstd", []string{"zstd"}, zs(bytes.Repeat([]byte("a"), MaxBodySize)), 200},
		{"over max size zstd", []string{"zstd"}, zs(bytes.Repeat([]byte("a"), MaxBodySize+1)), 413},
	} {
		got, err := DecodeBody(c.encoding, c.body)
		if status(err) != c.want {
			t.Errorf("%s: status = %d, want %d, err: %v", c.name, status(err), c.want, err)
		}
		if err == nil && len(c.encoding) > 0 && c.name != "max size zstd" && !bytes.Equal(got, data) {
			t.Errorf("%s: body changed", c.name)
		}
	}
}

// 1 GiB 的压缩炸弹在超过上限后立即停止
func TestDecodeBodyBomb(t *testing.T) {

	var gzBuf, zsBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	zw, _ := zstd.NewWriter(&zsBuf)
	chunk := make([]byte, 1<<20)
	for range 1024 {
		_, _ = gw.Write(chunk)
		_, _ = zw.Write(chunk)
	}
	_ = gw.Close()
	_ = zw.Close()

	for encoding, body := range map[string][]byte{"gzip": gzBuf.Bytes(), "zstd": zsBuf.Bytes()} {

		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := DecodeBody([]string{encoding}, body)
		runtime.ReadMemStats(&after)

		if status(err) != 413 {
			t.Errorf("%s: status = %d, want 413", encoding, status(err))
		}

		if total := after.TotalAlloc - before.TotalAlloc; total > 256<<20 {
			t.Errorf("%s: allocated %d MiB", encoding, total>>20)
		}
	}
}

func TestParseRequest(t *testing.T) {

	for _, c := range []struct {
		name, body, query string
		header            map[string]string
		want              int
		model             string
	}{
		{"body model", valid, "", nil, 200, "jev-latest"},
		{"query model", `{"state":"a","questions":{}}`, "model=jev-preview", nil, 200, "jev-preview"},
		{"same model", valid, "model=jev-latest", nil, 200, "jev-latest"},
		{"model conflict", valid, "model=jev-preview", nil, 400, ""},
		{"query model conflict", `{}`, "model=a&model=b", nil, 400, ""},
		{"no model", `{"state":"a"}`, "", nil, 400, ""},
		{"null model", `{"model":null}`, "", nil, 400, ""},
		{"not json", `hello`, "", nil, 400, ""},
		{"array", `[]`, "", nil, 400, ""},
		{"null", `null`, "", nil, 400, ""},
		{"trailing data", valid + `{}`, "", nil, 400, ""},
		{"assets", `{"model":"m","assets":{"a":{"data_base64":"x"}}}`, "", nil, 400, ""},
		{"box", `{"model":"m","questions":{"a":{"type":"noul"},"b":{"type":"box"}}}`, "", nil, 400, ""},
		{"image header", valid, "", map[string]string{HeaderImages: "true"}, 400, ""},
		{"multipart", valid, "", map[string]string{"Content-Type": "multipart/form-data; boundary=x"}, 415, ""},
	} {

		header := http.Header{}
		header.Set("Content-Type", "application/json")
		header.Set(HeaderLongContext, "true")
		for k, v := range c.header {
			header.Set(k, v)
		}

		query, _ := url.ParseQuery(c.query)

		req, err := ParseRequest(header, query, []byte(c.body))
		if status(err) != c.want {
			t.Errorf("%s: status = %d, want %d, err: %v", c.name, status(err), c.want, err)
			continue
		}

		if err == nil && (req.Model != c.model || string(req.Body) != c.body || req.LongContext != "true") {
			t.Errorf("%s: request = %+v", c.name, req)
		}
	}
}

func TestClassify(t *testing.T) {
	for status, want := range map[int]struct {
		kind        ErrorKind
		passthrough bool
	}{
		400: {KindRequest, true}, 413: {KindRequest, true}, 415: {KindRequest, true}, 422: {KindRequest, true},
		401: {KindCredential, false}, 402: {KindCredential, false}, 403: {KindCredential, false},
		404: {KindUpstream, true}, 429: {KindUpstream, true}, 529: {KindUpstream, true},
		500: {KindUpstream, false}, 502: {KindUpstream, false}, 503: {KindUpstream, false},
	} {
		if Classify(status) != want.kind || IsPassthroughError(status) != want.passthrough {
			t.Errorf("%d: kind = %d, passthrough = %t", status, Classify(status), IsPassthroughError(status))
		}
	}
}

func TestLogData(t *testing.T) {

	b64 := strings.Repeat("iVBORw0KGgo", 500)
	text := strings.Repeat("普通文本 plain text ", 200)

	data := LogData([]byte(`{"state":["` + b64 + `",{"a":"see data:image/png;base64,` + b64 + ` end"}],"text":"` + text + `","n":1}`))

	state := data["state"].([]any)
	if s := state[0].(string); strings.Contains(s, "iVBOR") {
		t.Errorf("base64 not omitted: %.80s", s)
	}
	if s := state[1].(map[string]any)["a"].(string); strings.Contains(s, "iVBOR") || !strings.HasPrefix(s, "see data:image/png;base64,[") || !strings.HasSuffix(s, " end") {
		t.Errorf("data uri not omitted: %.80s", s)
	}
	if data["text"] != text {
		t.Error("text changed")
	}
}
