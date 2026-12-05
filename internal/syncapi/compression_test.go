package syncapi

import (
	"bytes"
	"compress/gzip"
	"net/http/httptest"
	"strings"
	"testing"
)

func gzipBody(t *testing.T, body string) []byte {
	t.Helper()
	var output bytes.Buffer
	writer := gzip.NewWriter(&output)
	if _, err := writer.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func TestDecodeCompressedRequest(t *testing.T) {
	valid := gzipBody(t, `{"name":"fixture"}`)
	for _, test := range []struct {
		name     string
		encoding string
		body     []byte
		want     error
	}{
		{"valid", "gzip", valid, nil},
		{"invalid checksum", "gzip", append(append([]byte{}, valid[:len(valid)-1]...), valid[len(valid)-1]^1), badRequest},
		{"decoded limit", "gzip", gzipBody(t, `{"name":"`+strings.Repeat("x", maxBody)+`"}`), tooLarge},
		{"unknown encoding", "br", valid, apiError{415, "unsupported_encoding"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest("POST", "/", bytes.NewReader(test.body))
			request.Header.Set("Content-Encoding", test.encoding)
			var result struct{ Name string }
			if err := decode(httptest.NewRecorder(), request, &result); err != test.want {
				t.Fatalf("decode: got %v, want %v", err, test.want)
			}
			if test.want == nil && result.Name != "fixture" {
				t.Fatalf("decoded unexpected body: %q", result.Name)
			}
		})
	}
}
